package mcp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/toskar-core/internal/plugbox"
	"github.com/yeixio/toskar-core/internal/updates"
)

// An MCP bundle (.mcpb) is a ZIP with a server and a manifest.json that says
// how to start it and what to ask the person (#587, docs/plugins.md). Reading
// one runs nothing. Installing one unpacks it to a folder of its own, and from
// there it is a tool source like any other.

// MaxBundle is the largest bundle file taken.
const MaxBundle = 512 << 20

const (
	maxUnpacked = 2 << 30
	maxFiles    = 100_000
	maxManifest = 1 << 20
	// uploadKept is how long a file that was read waits to be installed.
	uploadKept = time.Hour
	uploadDir  = ".upload"
)

// BundleRef is the bundle a source was installed from.
type BundleRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Author  string `json:"author,omitempty"`
	// Publisher is who signed it, by a name an authority vouched for.
	Publisher   string `json:"publisher,omitempty"`
	Description string `json:"description,omitempty"`
	// File is the SHA-256 of the file it came in.
	File string `json:"file,omitempty"`
	// Listed is which plugin of the directory it is, when it's one.
	Listed *Listing `json:"listed,omitempty"`
	// Folder is where it is unpacked, slash-separated from the plugins
	// folder.
	Folder string `json:"folder"`
	// Settings are what was typed into its settings, without the secret
	// ones, for its next version.
	Settings map[string]string `json:"settings,omitempty"`

	// Sandboxed is set for one that only ever starts in a sandbox, where
	// it sees Folders and reaches Hosts, and nothing else of the person's.
	Sandboxed bool             `json:"sandboxed,omitempty"`
	Hosts     []plugbox.Host   `json:"hosts,omitempty"`
	Folders   []plugbox.Folder `json:"folders,omitempty"`
}

// Bundle is what a file says about itself, for the person to read before
// anything of it runs.
type Bundle struct {
	// ID is the file's SHA-256. Give it to Add to install the file.
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	Homepage    string `json:"homepage,omitempty"`
	// Signature is none, unknown when nobody trusted vouches for the
	// signer, signed, or expired. The last two come with a Publisher, and
	// the Issuer who vouches for that name.
	Signature string       `json:"signature"`
	Publisher string       `json:"publisher,omitempty"`
	Issuer    string       `json:"issuer,omitempty"`
	Fields    []Field      `json:"fields"`
	Tools     []BundleTool `json:"tools"`
	// Blocked is set when the rules here don't allow it: off, or listed
	// for one that isn't on the list.
	Blocked string `json:"blocked,omitempty"`
	// Missing names a program it needs that is not installed.
	Missing string `json:"missing,omitempty"`
	// Installed is the version of it that is already here.
	Installed string `json:"installed,omitempty"`
	// InstalledAuthor is who made the installed version, when that is
	// someone else.
	InstalledAuthor string `json:"installed_author,omitempty"`
	// InstalledPublisher is who signed the installed version, when this
	// file isn't signed by them.
	InstalledPublisher string `json:"installed_publisher,omitempty"`
	// NewNetwork is what of Network the installed version didn't ask for.
	NewNetwork []string `json:"new_network,omitempty"`
	// Reaches is what the installed version may reach, when the person
	// chooses that.
	Reaches []string `json:"reaches,omitempty"`

	// Sandbox is on when it will run in a sandbox here, missing when this
	// computer could have one but lacks a program for it, or off.
	Sandbox string `json:"sandbox"`
	// Network is what it asks to reach: hosts, * for any site, and the
	// label of a setting for the address given there, in braces. It is
	// nil when the file doesn't say, and the person chooses.
	Network *[]string `json:"network,omitempty"`
	// Folders are the settings whose folders and files it may use, by
	// label.
	Folders []BundleFolder `json:"folders"`
}

// BundleFolder is a folder or file setting, and what a bundle does there.
type BundleFolder struct {
	Label string `json:"label"`
	Write bool   `json:"write"`
	// New is one the installed version didn't use, or only read.
	New bool `json:"new,omitempty"`
}

// BundleTool is a tool a bundle's manifest lists.
type BundleTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type bundleManifest struct {
	// file is the SHA-256 of the whole file.
	file            string
	signed          signature
	ManifestVersion string       `json:"manifest_version"`
	DXTVersion      string       `json:"dxt_version"`
	Name            string       `json:"name"`
	DisplayName     string       `json:"display_name"`
	Version         string       `json:"version"`
	Description     string       `json:"description"`
	Author          bundleAuthor `json:"author"`
	Homepage        string       `json:"homepage"`
	Documentation   string       `json:"documentation"`
	Server          struct {
		Type       string        `json:"type"`
		EntryPoint string        `json:"entry_point"`
		Config     *bundleConfig `json:"mcp_config"`
	} `json:"server"`
	Localization  bundleLanguages `json:"localization"`
	Tools         []BundleTool    `json:"tools"`
	UserConfig    bundleSettings  `json:"user_config"`
	Compatibility struct {
		Toskar    string   `json:"toskar"`
		Platforms []string `json:"platforms"`
	} `json:"compatibility"`
	Meta struct {
		Toskar struct {
			Keywords []string `json:"keywords"`
			// Network and Folders are nil when the file doesn't say.
			Network *[]string `json:"network"`
			Folders *[]struct {
				Setting string `json:"setting"`
				Write   bool   `json:"write"`
			} `json:"folders"`
		} `json:"ai.toskar"`
	} `json:"_meta"`
}

type bundleConfig struct {
	Command   string                  `json:"command"`
	Args      []string                `json:"args"`
	Env       map[string]string       `json:"env"`
	Overrides map[string]bundleConfig `json:"platform_overrides"`
}

// bundleAuthor is an object, or a name alone in older files.
type bundleAuthor struct{ Name string }

func (a *bundleAuthor) UnmarshalJSON(b []byte) error {
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(b, &a.Name) == nil {
		return nil
	}
	err := json.Unmarshal(b, &obj)
	a.Name = obj.Name
	return err
}

// bundleSetting is one value a bundle asks the person for.
type bundleSetting struct {
	key         string
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Required    bool            `json:"required"`
	Default     json.RawMessage `json:"default"`
	Multiple    bool            `json:"multiple"`
	Sensitive   bool            `json:"sensitive"`
	Min         *float64        `json:"min"`
	Max         *float64        `json:"max"`
}

// bundleSettings keeps the manifest's order, which is the form's.
type bundleSettings []bundleSetting

func (s *bundleSettings) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		var one bundleSetting
		if err := dec.Decode(&one); err != nil {
			return err
		}
		one.key, _ = key.(string)
		*s = append(*s, one)
	}
	return nil
}

func (s bundleSetting) label() string {
	if s.Title != "" {
		return s.Title
	}
	return s.key
}

func (s bundleSetting) path() bool { return s.Type == "directory" || s.Type == "file" }

// defaultValue is the default as the form shows it, one per line when there
// can be several.
func (s bundleSetting) defaultValue() string {
	var list []any
	if json.Unmarshal(s.Default, &list) != nil {
		var one any
		if json.Unmarshal(s.Default, &one) != nil || one == nil {
			return ""
		}
		list = []any{one}
	}
	lines := make([]string, 0, len(list))
	for _, v := range list {
		text := fmt.Sprint(v)
		if n, ok := v.(float64); ok {
			text = strconv.FormatFloat(n, 'f', -1, 64)
		}
		lines = append(lines, bundleVars("").Replace(text))
	}
	return strings.Join(lines, "\n")
}

func (s bundleSetting) field() Field {
	f := Field{Key: s.key, Label: s.label(), Help: s.Description, Secret: s.Sensitive, Optional: !s.Required, Default: s.defaultValue()}
	switch {
	case s.Multiple && s.path():
		f.Kind = "folders"
	case s.Type == "directory":
		f.Kind = "folder"
	case s.Type == "file":
		f.Kind = "file"
	case s.Type == "boolean":
		f.Kind = "switch"
	case s.Type == "number":
		f.Kind = "number"
	}
	return f
}

// read turns what the person typed into the setting's values.
func (s bundleSetting) read(typed string, given bool) ([]string, error) {
	if !given {
		typed = s.defaultValue()
	}
	typed = strings.TrimSpace(typed)
	if s.Type == "boolean" {
		return []string{strconv.FormatBool(typed == "true")}, nil
	}
	if typed == "" {
		if s.Required {
			return nil, fmt.Errorf("still needed: %s", s.label())
		}
		return nil, nil
	}
	if s.Type == "number" {
		n, err := strconv.ParseFloat(typed, 64)
		switch {
		case err != nil:
			return nil, fmt.Errorf("%s must be a number", s.label())
		case s.Min != nil && n < *s.Min:
			return nil, fmt.Errorf("%s can't be less than %v", s.label(), *s.Min)
		case s.Max != nil && n > *s.Max:
			return nil, fmt.Errorf("%s can't be more than %v", s.label(), *s.Max)
		}
	}
	values := []string{typed}
	if s.Multiple {
		values = strings.FieldsFunc(typed, func(r rune) bool { return r == '\n' || r == '\r' })
	}
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if s.path() {
			v = expandHome(v)
		}
		out = append(out, v)
	}
	return out, nil
}

// bundleVars replaces what a manifest may say in place of a path. dir is the
// bundle's folder, or empty to leave that one as it is.
func bundleVars(dir string) *strings.Replacer {
	home, _ := os.UserHomeDir()
	sep := string(os.PathSeparator)
	pairs := []string{
		"${HOME}", home, "${DESKTOP}", filepath.Join(home, "Desktop"), "${DOCUMENTS}", filepath.Join(home, "Documents"),
		"${DOWNLOADS}", filepath.Join(home, "Downloads"), "${pathSeparator}", sep, "${/}", sep,
	}
	if dir != "" {
		pairs = append(pairs, "${__dirname}", dir)
	}
	return strings.NewReplacer(pairs...)
}

// bundlePlatform is what manifests call this operating system.
func bundlePlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func (b *bundleManifest) title() string {
	if b.DisplayName != "" {
		return b.DisplayName
	}
	return b.Name
}

// check says why a manifest can't be used here.
func (b *bundleManifest) check(version string) error {
	switch {
	case b.ManifestVersion == "" && b.DXTVersion == "":
		return errors.New("its manifest.json doesn't say its manifest_version")
	case b.slug() == "" || b.Version == "":
		return errors.New("its manifest.json has no name or version")
	case !slices.Contains([]string{"node", "python", "binary", "uv"}, b.Server.Type):
		return fmt.Errorf("it needs a kind of server Toskar doesn't run: %q", b.Server.Type)
	case b.Server.EntryPoint == "" && (b.Server.Config == nil || b.Server.Config.Command == ""):
		return errors.New("its manifest.json doesn't say how to start it")
	case len(b.Compatibility.Platforms) > 0 && !slices.Contains(b.Compatibility.Platforms, bundlePlatform()):
		return fmt.Errorf("%s isn't made for this computer's operating system", b.title())
	}
	oldest, ok := strings.CutPrefix(strings.TrimSpace(b.Compatibility.Toskar), ">=")
	if oldest = strings.TrimSpace(oldest); ok && !strings.HasSuffix(version, "-dev") && updates.Newer(oldest, version) {
		return fmt.Errorf("%s needs Toskar %s or later, and this is %s", b.title(), oldest, version)
	}
	return nil
}

// config is how to start the server on this operating system.
func (b *bundleManifest) config() bundleConfig {
	var c bundleConfig
	if b.Server.Config != nil {
		c = *b.Server.Config
	}
	env := map[string]string{}
	for k, v := range c.Env {
		env[k] = v
	}
	if o, ok := c.Overrides[bundlePlatform()]; ok {
		if o.Command != "" {
			c.Command = o.Command
		}
		if o.Args != nil {
			c.Args = o.Args
		}
		for k, v := range o.Env {
			env[k] = v
		}
	}
	c.Env = env
	if c.Command != "" {
		return c
	}
	entry := "${__dirname}/" + b.Server.EntryPoint
	switch b.Server.Type {
	case "node", "python":
		c.Command, c.Args = b.Server.Type, []string{entry}
	case "uv":
		c.Command, c.Args = "uv", []string{"run", "--directory", "${__dirname}", b.Server.EntryPoint}
	default:
		c.Command = entry
	}
	return c
}

var bundleValueRe = regexp.MustCompile(`\$\{user_config\.([^}]+)\}`)

// writes says whether it asks to change things in the folder chosen for a
// setting. One that doesn't say might.
func (b *bundleManifest) writes(key string) bool {
	folders := b.Meta.Toskar.Folders
	if folders == nil {
		return true
	}
	for _, f := range *folders {
		if f.Setting == key {
			return f.Write
		}
	}
	return false
}

// uvHosts are where uv gets the packages a bundle lists.
var uvHosts = []string{"pypi.org", "files.pythonhosted.org"}

// asks is the network part of the install page, or nil when the bundle
// doesn't say what it needs.
func (b *bundleManifest) asks() *[]string {
	if b.Meta.Toskar.Network == nil {
		return nil
	}
	out := []string{}
	for _, n := range *b.Meta.Toskar.Network {
		for _, s := range b.UserConfig {
			if n == "${user_config."+s.key+"}" {
				n = "{" + s.label() + "}"
			}
		}
		out = append(out, n)
	}
	if b.Server.Type == "uv" {
		out = append(out, uvHosts...)
	}
	return &out
}

// hosts are the addresses it may reach: the ones it asks for, with the
// person's settings in place, or the ones they chose when it doesn't say.
func (b *bundleManifest) hosts(values map[string][]string, chosen *[]string) ([]plugbox.Host, error) {
	var out []plugbox.Host
	add := func(raw string, typed bool) error {
		h, err := plugbox.ParseHost(raw, typed)
		if err == nil && !slices.Contains(out, h) {
			out = append(out, h)
		}
		return err
	}
	if b.Meta.Toskar.Network == nil {
		if chosen == nil {
			return nil, fmt.Errorf("%s doesn't say what it needs to reach. Choose what it may", b.title())
		}
		for _, raw := range *chosen {
			if err := add(raw, true); err != nil {
				return nil, err
			}
		}
	} else {
		for _, raw := range *b.Meta.Toskar.Network {
			m := bundleValueRe.FindStringSubmatch(raw)
			if m == nil {
				if err := add(raw, false); err != nil {
					return nil, fmt.Errorf("its manifest.json isn't right: %w", err)
				}
				continue
			}
			if m[0] != raw {
				return nil, fmt.Errorf("its manifest.json isn't right: %q mixes a setting with an address", raw)
			}
			for _, v := range values[m[1]] {
				if err := add(v, true); err != nil {
					return nil, err
				}
			}
		}
	}
	if b.Server.Type == "uv" {
		for _, raw := range uvHosts {
			_ = add(raw, false)
		}
	}
	return out, nil
}

// spec is the source to add, with the person's values in place. The bundle's
// own folder stays as ${__dirname} until the server starts, so a data folder
// that moves takes its plugins along.
func (b *bundleManifest) spec(typed map[string]string, network *[]string, sandboxed bool) (Spec, error) {
	values, secret := map[string][]string{}, map[string]bool{}
	plain, hiddenSettings := map[string]string{}, map[string]string{}
	for _, s := range b.UserConfig {
		text, given := typed[s.key]
		v, err := s.read(text, given)
		if err != nil {
			return Spec{}, err
		}
		if given && s.Sensitive {
			hiddenSettings[s.key] = text
		} else if given {
			plain[s.key] = text
		}
		values[s.key], secret[s.key] = v, s.Sensitive
	}
	fill := func(text string) (string, bool) {
		hidden := false
		out := bundleValueRe.ReplaceAllStringFunc(text, func(m string) string {
			key := bundleValueRe.FindStringSubmatch(m)[1]
			hidden = hidden || secret[key] && len(values[key]) > 0
			return strings.Join(values[key], ",")
		})
		return out, hidden
	}
	c := b.config()
	out := Spec{
		Name: b.title(), Command: c.Command, Env: map[string]string{}, Headers: map[string]string{},
		Keywords: cleanKeywords(b.Meta.Toskar.Keywords), hidden: map[string]bool{}, secretSettings: hiddenSettings,
		Bundle: &BundleRef{Settings: plain, Name: b.Name, Version: b.Version, Author: b.Author.Name, Publisher: b.signed.Publisher, File: b.file, Description: truncate(b.Description, 600), Folder: b.folder()},
	}
	if ref := out.Bundle; sandboxed {
		hosts, err := b.hosts(values, network)
		if err != nil {
			return Spec{}, err
		}
		ref.Sandboxed, ref.Hosts = true, hosts
		for _, s := range b.UserConfig {
			if !s.path() {
				continue
			}
			for _, p := range values[s.key] {
				if err := plugbox.CheckFolder(p); err != nil {
					return Spec{}, err
				}
				ref.Folders = append(ref.Folders, plugbox.Folder{Path: filepath.Clean(p), Write: b.writes(s.key)})
			}
		}
	}
	for _, a := range c.Args {
		if m := bundleValueRe.FindStringSubmatch(a); m != nil && m[0] == a && b.UserConfig.several(m[1]) {
			// Each folder chosen is an argument of its own.
			out.Args = append(out.Args, values[m[1]]...)
			continue
		}
		v, hide := fill(a)
		if hide {
			out.hidden["arg:"+strconv.Itoa(len(out.Args))] = true
		}
		out.Args = append(out.Args, v)
	}
	for k, a := range c.Env {
		v, hide := fill(a)
		if v == "" {
			// A setting left blank is one the server never sees.
			continue
		}
		out.Env[k] = v
		if hide {
			out.hidden["env:"+k] = true
		}
	}
	return out, nil
}

func (s bundleSettings) several(key string) bool {
	return slices.ContainsFunc(s, func(one bundleSetting) bool { return one.key == key && one.Multiple })
}

func (b *bundleManifest) slug() string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(b.Name), "-"), "-")
}

var versionRe = regexp.MustCompile(`[^A-Za-z0-9.+-]+`)

func (b *bundleManifest) folder() string {
	v := strings.Trim(versionRe.ReplaceAllString(b.Version, "-"), ".-")
	if v == "" {
		v = "unknown"
	}
	return path.Join(b.slug(), "v"+v)
}

// bundleFile is an open bundle.
type bundleFile struct {
	*zip.Reader
	io.Closer
}

// openBundle reads a file's signature and manifest and checks every path in
// it, without unpacking anything.
func (m *Manager) openBundle(file string) (*bundleFile, *bundleManifest, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	z, b, err := m.readBundleFile(f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return &bundleFile{Reader: z, Closer: f}, b, nil
}

func (m *Manager) readBundleFile(f *os.File) (*zip.Reader, *bundleManifest, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	signed, end, err := m.checkSignature(f, info.Size())
	if err != nil {
		return nil, nil, err
	}
	z, err := zip.NewReader(unsignedPart{f, end}, info.Size())
	if err != nil {
		return nil, nil, errors.New("that file isn't an MCP bundle: it can't be opened as a ZIP")
	}
	b, err := readBundle(z, m.version)
	if err != nil {
		return nil, nil, err
	}
	b.signed = signed
	return z, b, nil
}

func readBundle(z *zip.Reader, version string) (*bundleManifest, error) {
	if len(z.File) > maxFiles {
		return nil, errors.New("that bundle has too many files in it")
	}
	var manifest *zip.File
	var size uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return nil, fmt.Errorf("that bundle isn't safe to unpack: %q would leave its folder", f.Name)
		}
		if mode := f.Mode(); !mode.IsRegular() && !mode.IsDir() {
			return nil, fmt.Errorf("that bundle isn't safe to unpack: %q is a link", f.Name)
		}
		if size += f.UncompressedSize64; f.UncompressedSize64 > maxUnpacked || size > maxUnpacked {
			return nil, errors.New("that bundle is too big to unpack")
		}
		if f.Name == "manifest.json" {
			manifest = f
		}
	}
	if manifest == nil {
		return nil, errors.New("that file isn't an MCP bundle: it has no manifest.json")
	}
	r, err := manifest.Open()
	if err != nil {
		return nil, fmt.Errorf("its manifest.json can't be read: %w", err)
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err != nil || len(raw) > maxManifest {
		return nil, errors.New("its manifest.json can't be read")
	}
	var m bundleManifest
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), &m); err != nil {
		return nil, fmt.Errorf("its manifest.json isn't right: %w", err)
	}
	return &m, m.check(version)
}

// unpack writes the files to dir, which must not exist yet.
func unpack(z *zip.Reader, dir string) error {
	left := int64(maxUnpacked)
	for _, f := range z.File {
		to := filepath.Join(dir, filepath.FromSlash(f.Name))
		if f.Mode().IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if f.Mode()&0o111 != 0 {
			perm = 0o755
		}
		n, err := unpackFile(f, to, perm, left)
		if err != nil {
			return fmt.Errorf("%s couldn't be unpacked: %w", f.Name, err)
		}
		left -= n
	}
	return nil
}

func unpackFile(f *zip.File, to string, perm os.FileMode, left int64) (int64, error) {
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	// O_EXCL refuses a second file of the same name, also one that differs
	// only by case where the disk doesn't tell them apart.
	w, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	// What a ZIP says about sizes may be wrong, so count.
	n, err := io.Copy(w, io.LimitReader(r, left+1))
	if err == nil && n > left {
		err = errors.New("the bundle is too big")
	}
	return n, errors.Join(err, w.Close())
}

// ReadBundle keeps a bundle file and says what is in it. Nothing of it is
// unpacked or run. It waits an hour to be installed. What it says is in lang,
// such as pt-BR, when the file has a translation near it.
func (m *Manager) ReadBundle(r io.Reader, lang string) (Bundle, error) {
	if m.BundlesOff != "" {
		return Bundle{}, errors.New(m.BundlesOff)
	}
	if m.PluginsDir == "" {
		return Bundle{}, errors.New("this Toskar has no folder for plugins")
	}
	rules := m.PluginRules()
	if rules.Mode == PluginsOff {
		return Bundle{}, rules.err("", "")
	}
	uploads := filepath.Join(m.PluginsDir, uploadDir)
	m.dropUploads(m.now().Add(-uploadKept))
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		return Bundle{}, err
	}
	tmp, err := os.CreateTemp(uploads, "reading-*")
	if err != nil {
		return Bundle{}, err
	}
	defer os.Remove(tmp.Name())
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, sum), r)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return Bundle{}, fmt.Errorf("the file couldn't be read: %w", err)
	}
	z, b, err := m.openBundle(tmp.Name())
	if err != nil {
		return Bundle{}, err
	}
	shown := b.in(z, lang)
	z.Close()
	id := hex.EncodeToString(sum.Sum(nil))
	if err := os.Rename(tmp.Name(), filepath.Join(uploads, id)); err != nil {
		return Bundle{}, err
	}
	out := Bundle{ID: id, Name: b.title(), Version: b.Version, Description: shown.Description, Author: b.Author.Name, Signature: b.signed.State, Publisher: b.signed.Publisher, Issuer: b.signed.Issuer, Blocked: rules.blocks(b.signed.Publisher, id), Fields: []Field{}, Tools: []BundleTool{}, Folders: []BundleFolder{}, Network: shown.asks(), Sandbox: sandboxHere()}
	for _, page := range []string{b.Homepage, b.Documentation} {
		if out.Homepage == "" && strings.HasPrefix(page, "https://") {
			out.Homepage = page
		}
	}
	for _, s := range shown.UserConfig {
		out.Fields = append(out.Fields, s.field())
		if s.path() {
			out.Folders = append(out.Folders, BundleFolder{Label: s.label(), Write: b.writes(s.key)})
		}
	}
	out.Tools = append(out.Tools, shown.Tools...)
	if c := b.config().Command; !inBundle(c) && (c != "python" || MissingRuntime("python3") != "") {
		out.Missing = MissingRuntime(c)
	}
	m.mu.Lock()
	old := m.bundleSourceLocked(b.slug())
	var oldID string
	var ref BundleRef
	if old != nil {
		oldID, ref = old.id, *old.spec.Bundle
	}
	m.mu.Unlock()
	if old != nil {
		m.compare(&out, b, oldID, ref)
	}
	return out, nil
}

func sandboxHere() string {
	switch err := plugbox.Available(); {
	case err == nil:
		return "on"
	case errors.Is(err, plugbox.ErrNoBubblewrap):
		return "missing"
	}
	return "off"
}

// dropUploads deletes files that were read before a time and not installed.
func (m *Manager) dropUploads(before time.Time) {
	if m.PluginsDir == "" {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(m.PluginsDir, uploadDir))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.ModTime().Before(before) {
			_ = os.Remove(filepath.Join(m.PluginsDir, uploadDir, e.Name()))
		}
	}
}

// bundleSourceLocked is the source installed from the bundle of that name.
func (m *Manager) bundleSourceLocked(slug string) *server {
	for _, s := range m.servers {
		if s.spec.Bundle != nil && path.Dir(s.spec.Bundle.Folder) == slug {
			return s
		}
	}
	return nil
}

var bundleIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// addBundle installs a file ReadBundle kept: it unpacks it, then adds it as
// any source is. Nothing stays when it can't start.
func (m *Manager) addBundle(ctx context.Context, req AddRequest) (Added, error) {
	if m.BundlesOff != "" {
		return Added{}, errors.New(m.BundlesOff)
	}
	if !bundleIDRe.MatchString(req.Bundle) || m.PluginsDir == "" {
		return Added{}, errors.New("choose the file again")
	}
	file := filepath.Join(m.PluginsDir, uploadDir, req.Bundle)
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		return Added{}, errors.New("choose the file again: it waited too long to be installed")
	}
	z, b, err := m.openBundle(file)
	if err != nil {
		return Added{}, err
	}
	defer z.Close()
	b.file = req.Bundle
	if err := m.PluginRules().err(b.signed.Publisher, b.file); err != nil {
		return Added{}, err
	}
	// One at a time, so two can't unpack to the same folder.
	m.bundleMu.Lock()
	defer m.bundleMu.Unlock()
	m.mu.Lock()
	old := m.bundleSourceLocked(b.slug())
	m.mu.Unlock()
	if old != nil {
		if !req.Update {
			return Added{}, fmt.Errorf("%s is already installed, version %s. Choose the file again to update it", old.spec.Name, old.spec.Bundle.Version)
		}
		if err := m.updateBundle(ctx, old, z.Reader, b, req); err != nil {
			return Added{}, err
		}
		z.Close()
		_ = os.Remove(file)
		m.matchListed(ctx, m.keptPlugins())
		return Added{Server: m.view(old)}, nil
	}
	spec, err := b.spec(req.Values, req.Network, plugbox.Available() == nil)
	if err != nil {
		return Added{}, err
	}
	own := filepath.Join(m.PluginsDir, b.slug())
	// What an install that was cut short left behind.
	if err := os.RemoveAll(own); err != nil {
		return Added{}, err
	}
	err = unpack(z.Reader, filepath.Join(m.PluginsDir, filepath.FromSlash(spec.Bundle.Folder)))
	var added Added
	if err == nil {
		err = os.MkdirAll(filepath.Join(own, "data"), 0o700)
	}
	if err == nil {
		added, err = m.add(ctx, spec, req.RedirectBase)
	}
	if err != nil {
		_ = os.RemoveAll(own)
		return Added{}, err
	}
	z.Close()
	_ = os.Remove(file)
	m.matchListed(ctx, m.keptPlugins())
	return added, nil
}

// removeBundle deletes what a bundle was unpacked to, and what it wrote.
func (m *Manager) removeBundle(ref *BundleRef) error {
	slug, _, _ := strings.Cut(ref.Folder, "/")
	if m.PluginsDir == "" || slug == "" || !filepath.IsLocal(slug) {
		return nil
	}
	return os.RemoveAll(filepath.Join(m.PluginsDir, slug))
}

// inBundle reports a command that is a file of the bundle's rather than a
// program on this computer.
func inBundle(command string) bool { return strings.ContainsAny(command, `/\`) }

// placed is a spec ready to start: a bundle's own folder put in, and its
// program found.
func (m *Manager) placed(s Spec) Spec {
	if s.Bundle == nil {
		return s
	}
	s = s.clone()
	plugins := m.PluginsDir
	if real, err := filepath.EvalSymlinks(plugins); err == nil {
		plugins = real
	}
	dir := filepath.Join(plugins, filepath.FromSlash(s.Bundle.Folder))
	vars := bundleVars(dir)
	s.Dir, s.Command = dir, vars.Replace(s.Command)
	for i, a := range s.Args {
		s.Args[i] = vars.Replace(a)
	}
	for k, v := range s.Env {
		s.Env[k] = vars.Replace(v)
	}
	switch {
	case inBundle(s.Command):
		s.Command = filepath.FromSlash(s.Command)
		if !filepath.IsAbs(s.Command) {
			s.Command = filepath.Join(dir, s.Command)
		}
		if runtime.GOOS == "windows" && filepath.Ext(s.Command) == "" {
			s.Command += ".exe"
		}
		// A ZIP made on Windows doesn't say what may be run.
		if rel, err := filepath.Rel(dir, s.Command); err == nil && filepath.IsLocal(rel) {
			if info, err := os.Stat(s.Command); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 == 0 {
				_ = os.Chmod(s.Command, 0o755)
			}
		}
	case s.Command == "python" && MissingRuntime("python") != "" && MissingRuntime("python3") == "":
		s.Command = "python3"
	case s.Command == "uv" && s.Env["UV_PROJECT_ENVIRONMENT"] == "":
		// The packages it needs go beside the bundle, not into it.
		s.Env["UV_PROJECT_ENVIRONMENT"] = filepath.Join(filepath.Dir(dir), "data", "venv")
	}
	return s
}

// sandboxEnv is what a program in the sandbox is told: the language and time
// zone, the network's own certificates, and the plugin's settings.
func sandboxEnv(base []string, data string, add map[string]string) []string {
	var out []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, given := add[k]; given || !slices.Contains([]string{"LANG", "LC_ALL", "LC_CTYPE", "TERM", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE"}, k) {
			continue
		}
		out = append(out, kv)
	}
	path := "/usr/local/bin:/usr/bin:/bin"
	if add["PATH"] != "" {
		path = add["PATH"] + ":" + path
	}
	out = append(out, "HOME="+data, "TMPDIR=/tmp", "PATH="+path)
	for _, k := range sortedKeys(add) {
		if !slices.Contains([]string{"PATH", "HOME", "TMPDIR"}, k) {
			out = append(out, k+"="+add[k])
		}
	}
	return out
}

// startSandboxed starts a placed bundle's program in its sandbox. It never
// starts without one.
func (m *Manager) startSandboxed(ctx context.Context, srv *server, spec Spec, args []string) (Transport, error) {
	if err := plugbox.Available(); err != nil {
		return nil, fmt.Errorf("%s only runs in a sandbox: %w", spec.Name, err)
	}
	program, err := lookPath(spec.Command, searchPath())
	if err != nil {
		return nil, err
	}
	data := filepath.Join(filepath.Dir(spec.Dir), "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, err
	}
	env := maps.Clone(spec.Env)
	uv := baseCommand(spec.Command) == "uv"
	if uv {
		env["UV_CACHE_DIR"] = filepath.Join(data, "uv")
		// It uses the Python that's here.
		env["UV_PYTHON_DOWNLOADS"] = "never"
	}
	// Toskar's own data folder is hidden, also when it is inside a folder
	// the plugin was given.
	hidden := filepath.Dir(filepath.Dir(filepath.Dir(spec.Dir)))
	box := plugbox.Box{
		Dir: spec.Dir, Data: data, DirWritable: uv, Folders: spec.Bundle.Folders, Hosts: spec.Bundle.Hosts, Hidden: []string{hidden},
		Program: program, Args: args, Env: sandboxEnv(os.Environ(), data, env),
		Told: func(addr string, refused bool) {
			if refused {
				srv.logs.add("error", "Refused: it may not reach "+addr+".")
				return
			}
			if m.Reached != nil {
				m.Reached(context.WithoutCancel(ctx), false, spec.Name+" ("+addr+")", "the plugin connected")
			}
		},
	}
	if m.OwnPorts != nil {
		box.OwnPorts = m.OwnPorts()
	}
	cmd, ended, err := box.Command()
	if err != nil {
		return nil, err
	}
	return startCommand(cmd, spec.Command, ended, func(line string) { srv.logs.add("output", line) })
}
