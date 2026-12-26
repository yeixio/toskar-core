// Package backup writes everything Toskar holds that can't be downloaded
// again into one file encrypted with a passphrase, and puts it back (#1360).
//
// A backup is an age file (https://age-encryption.org, scrypt passphrase)
// holding a gzipped tar: manifest.json first, then the data folder's files
// under data/. Databases are copied with VACUUM INTO, so a backup taken while
// Toskar runs is consistent. Models, runtimes, logs and caches are left out:
// they can be downloaded or made again. The age CLI can open a backup too.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
	_ "modernc.org/sqlite"
)

// Ext is a backup file's extension.
const Ext = ".toskarbackup"

// Format is the manifest's format number.
const Format = 1

// dbName is the database's file name in a data folder.
const dbName = "toskar.db"

// ErrPassphrase is a wrong passphrase, or a file that isn't a backup.
var ErrPassphrase = errors.New("the passphrase doesn't open this backup")

// skipped are top-level entries of the data folder a backup leaves out.
var skipped = map[string]bool{
	"models": true, "runtimes": true, "logs": true, "browser": true,
	"code-runs": true, "image-jobs": true, "video-jobs": true, "cache": true,
	"backups": true, "restore-uploads": true, "tmp": true, "python": true, "pyenvs": true,
	SpeedsFile: true,
}

// SpeedsFile is where Toskar keeps how fast models ran on the computers it
// knows. A backup may be restored on a faster or slower one.
const SpeedsFile = "computer-speeds.json"

// skippedPaths are deeper paths left out, slash-separated from the data folder.
var skippedPaths = map[string]bool{"training/hf-cache": true}

// Manifest describes a backup.
type Manifest struct {
	Format    int       `json:"format"`
	CreatedAt time.Time `json:"created_at"`
	Version   string    `json:"version"`
	Node      string    `json:"node,omitempty"`
	// DB is the database's file name, when it isn't dbName.
	DB    string `json:"db,omitempty"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Options for Create.
type Options struct {
	// DataDir is the folder to back up.
	DataDir string
	// Folder is where the backup file goes.
	Folder     string
	Passphrase string
	Version    string
	Node       string
	// Exclude are more absolute paths to leave out, such as the backup
	// folder when it is inside the data folder.
	Exclude []string
	// DBPath is Toskar's database. One kept outside DataDir is backed up
	// under its file name, and restores into the data folder.
	DBPath string
	Now    func() time.Time
}

// Info is a backup file in a folder.
type Info struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// Create writes a backup into opts.Folder and returns it.
func Create(ctx context.Context, opts Options) (Info, error) {
	if strings.TrimSpace(opts.Passphrase) == "" {
		return Info{}, errors.New("a backup needs a passphrase")
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	if err := os.MkdirAll(opts.Folder, 0o700); err != nil {
		return Info{}, err
	}
	created := now().UTC()
	name := "toskar-" + created.Format("20060102-150405") + Ext
	final := filepath.Join(opts.Folder, name)
	tmp, err := os.CreateTemp(opts.Folder, ".toskar-backup-*")
	if err != nil {
		return Info{}, err
	}
	defer os.Remove(tmp.Name())
	staging, err := os.MkdirTemp("", "toskar-backup-db-*")
	if err != nil {
		tmp.Close()
		return Info{}, err
	}
	defer os.RemoveAll(staging)

	if err := write(ctx, tmp, opts, created, staging); err != nil {
		tmp.Close()
		return Info{}, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return Info{}, err
	}
	if err := tmp.Close(); err != nil {
		return Info{}, err
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return Info{}, err
	}
	st, err := os.Stat(final)
	if err != nil {
		return Info{}, err
	}
	return Info{Name: name, Path: final, Size: st.Size(), CreatedAt: created}, nil
}

type entry struct {
	rel  string // slash path under data/
	src  string // file to read
	info fs.FileInfo
}

func write(ctx context.Context, out io.Writer, opts Options, created time.Time, staging string) error {
	entries, err := collect(ctx, opts, staging)
	if err != nil {
		return err
	}
	r, err := age.NewScryptRecipient(opts.Passphrase)
	if err != nil {
		return err
	}
	enc, err := age.Encrypt(out, r)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)

	m := Manifest{Format: Format, CreatedAt: created, Version: opts.Version, Node: opts.Node, Files: len(entries)}
	if base := filepath.Base(opts.DBPath); opts.DBPath != "" && base != dbName {
		m.DB = base
	}
	for _, e := range entries {
		m.Bytes += e.info.Size()
	}
	body, _ := json.MarshalIndent(m, "", "  ")
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(body)), ModTime: created, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(body); err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := addFile(tw, e); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return enc.Close()
}

func addFile(tw *tar.Writer, e entry) error {
	f, err := os.Open(e.src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // removed since the walk, such as a finished job's file
		}
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	hdr := &tar.Header{Name: "data/" + e.rel, Mode: int64(st.Mode().Perm()), Size: st.Size(), ModTime: st.ModTime(), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, st.Size())
	return err
}

// collect lists the files to back up, with each database copied into
// staging first.
func collect(ctx context.Context, opts Options, staging string) ([]entry, error) {
	root, err := filepath.Abs(opts.DataDir)
	if err != nil {
		return nil, err
	}
	exclude := map[string]bool{}
	for _, p := range append(opts.Exclude, opts.Folder) {
		if abs, err := filepath.Abs(p); err == nil {
			exclude[abs] = true
		}
	}
	var out []entry
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil // unreadable entry: leave it out
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		top := strings.SplitN(rel, "/", 2)[0]
		if exclude[p] || skipped[top] || skippedPaths[rel] || keptBack(top) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		base := path.Base(rel)
		if strings.HasSuffix(base, "-wal") || strings.HasSuffix(base, "-shm") || strings.HasSuffix(base, "-journal") || strings.HasPrefix(base, ".toskar-backup-") {
			return nil
		}
		src := p
		if strings.HasSuffix(base, ".db") {
			copyTo := filepath.Join(staging, fmt.Sprintf("%d.db", len(out)))
			if err := snapshot(ctx, p, copyTo); err != nil {
				return fmt.Errorf("copy %s: %w", rel, err)
			}
			src = copyTo
		}
		info, err := os.Stat(src)
		if err != nil {
			return nil
		}
		out = append(out, entry{rel: rel, src: src, info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if opts.DBPath != "" {
		db, _ := filepath.Abs(opts.DBPath)
		if rel, rerr := filepath.Rel(root, db); rerr != nil || strings.HasPrefix(rel, "..") {
			copyTo := filepath.Join(staging, "outside.db")
			if err := snapshot(ctx, db, copyTo); err != nil {
				return nil, fmt.Errorf("copy the database: %w", err)
			}
			info, err := os.Stat(copyTo)
			if err != nil {
				return nil, err
			}
			out = append(out, entry{rel: filepath.Base(db), src: copyTo, info: info})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

// snapshot copies a SQLite database, consistent even while it's written.
func snapshot(ctx context.Context, src, dst string) error {
	db, err := sql.Open("sqlite", "file:"+uriPath(src)+"?mode=ro&_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", dst)
	return err
}

func uriPath(p string) string {
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(p))
}

// List returns the backups in folder, newest first.
func List(folder string) ([]Info, error) {
	des, err := os.ReadDir(folder)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Info
	for _, d := range des {
		if d.IsDir() || !strings.HasSuffix(d.Name(), Ext) || !strings.HasPrefix(d.Name(), "toskar-") {
			continue
		}
		st, err := d.Info()
		if err != nil {
			continue
		}
		created, err := time.Parse("20060102-150405", strings.TrimSuffix(strings.TrimPrefix(d.Name(), "toskar-"), Ext))
		if err != nil {
			created = st.ModTime()
		}
		out = append(out, Info{Name: d.Name(), Path: filepath.Join(folder, d.Name()), Size: st.Size(), CreatedAt: created.UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Prune deletes all but the newest keep backups in folder, and returns
// what it deleted. Only Toskar's own backup files are touched.
func Prune(folder string, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	list, err := List(folder)
	if err != nil {
		return nil, err
	}
	var gone []string
	for i, b := range list {
		if i < keep {
			continue
		}
		if err := os.Remove(b.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return gone, err
		}
		gone = append(gone, b.Name)
	}
	return gone, nil
}

// Open decrypts a backup and calls each for every file in it, after giving
// the manifest. A wrong passphrase is ErrPassphrase.
func Open(file, passphrase string, manifest func(Manifest) error, each func(rel string, hdr *tar.Header, r io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return err
	}
	dec, err := age.Decrypt(f, id)
	if err != nil {
		var noMatch *age.NoIdentityMatchError
		if errors.As(err, &noMatch) || strings.Contains(err.Error(), "header") {
			return ErrPassphrase
		}
		return err
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return fmt.Errorf("not a Toskar backup: %w", err)
	}
	tr := tar.NewReader(gz)
	first := true
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("the backup is damaged: %w", err)
		}
		if first {
			first = false
			if hdr.Name != "manifest.json" {
				return errors.New("not a Toskar backup: no manifest")
			}
			var m Manifest
			if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&m); err != nil {
				return fmt.Errorf("not a Toskar backup: %w", err)
			}
			if m.Format > Format {
				return fmt.Errorf("this backup was made by a newer Toskar (%s): update Toskar, then restore it", m.Version)
			}
			if manifest != nil {
				if err := manifest(m); err != nil {
					return err
				}
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := strings.CutPrefix(hdr.Name, "data/")
		if !ok || !safeRel(rel) {
			return fmt.Errorf("the backup holds an unsafe path: %q", hdr.Name)
		}
		if each != nil {
			if err := each(rel, hdr, tr); err != nil {
				return err
			}
		}
	}
	if first {
		return errors.New("not a Toskar backup: it is empty")
	}
	return nil
}

func safeRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." || part == "" || part == "." {
			return false
		}
	}
	return true
}

// Check reads a backup to the end without writing anything, and returns
// its manifest.
func Check(file, passphrase string) (Manifest, error) {
	var m Manifest
	err := Open(file, passphrase, func(got Manifest) error { m = got; return nil }, func(string, *tar.Header, io.Reader) error { return nil })
	return m, err
}

// stagedDir is where a backup waits, unpacked and checked, for Toskar's next
// start (#1581).
const stagedDir = ".restore-staged"

// stagedManifest is the staged backup's manifest, inside stagedDir.
const stagedManifest = ".manifest.json"

// Restore puts a backup into dataDir, which Toskar must not be using. It
// unpacks and checks the whole backup first; only then does it move what it
// replaces into a pre-restore-<time> folder in dataDir, so nothing is lost.
// It returns that folder, empty when nothing was replaced.
func Restore(file, passphrase, dataDir string, now time.Time) (Manifest, string, error) {
	m, err := Stage(file, passphrase, dataDir)
	if err != nil {
		return Manifest{}, "", err
	}
	_, aside, err := ApplyStaged(dataDir, now)
	return m, aside, err
}

// Stage unpacks and checks a backup into dataDir while Toskar runs, to take
// the place of what's there at its next start (ApplyStaged). A backup
// staged before is replaced. Nothing Toskar uses is touched.
func Stage(file, passphrase, dataDir string) (Manifest, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return Manifest{}, err
	}
	final := filepath.Join(dataDir, stagedDir)
	unpack, err := os.MkdirTemp(dataDir, ".restore-unpack-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(unpack)
	var m Manifest
	tops := map[string]bool{}
	err = Open(file, passphrase, func(got Manifest) error { m = got; return nil }, func(rel string, hdr *tar.Header, r io.Reader) error {
		tops[strings.SplitN(rel, "/", 2)[0]] = true
		dst := filepath.Join(unpack, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode).Perm() | 0o600
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		return os.Chtimes(dst, hdr.ModTime, hdr.ModTime)
	})
	if err != nil {
		return Manifest{}, err
	}
	if err := nameDB(unpack, m); err != nil {
		return Manifest{}, err
	}
	for top := range tops {
		if strings.HasSuffix(top, ".db") {
			file := filepath.Join(unpack, top)
			if _, err := os.Stat(file); err != nil {
				file = filepath.Join(unpack, dbName) // nameDB's
			}
			if err := integrity(file); err != nil {
				return Manifest{}, fmt.Errorf("%s in the backup is damaged: %w", top, err)
			}
		}
	}
	if err := portableConfig(filepath.Join(unpack, "config.json")); err != nil {
		return Manifest{}, err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return Manifest{}, err
	}
	if err := os.WriteFile(filepath.Join(unpack, stagedManifest), body, 0o600); err != nil {
		return Manifest{}, err
	}
	if err := os.RemoveAll(final); err != nil {
		return Manifest{}, err
	}
	if err := os.Rename(unpack, final); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// Staged is the backup waiting for the next start, if there is one.
func Staged(dataDir string) (Manifest, bool) {
	body, err := os.ReadFile(filepath.Join(dataDir, stagedDir, stagedManifest))
	if err != nil {
		return Manifest{}, false
	}
	var m Manifest
	if json.Unmarshal(body, &m) != nil {
		return Manifest{}, false
	}
	return m, true
}

// Unstage drops a staged backup.
func Unstage(dataDir string) error {
	return os.RemoveAll(filepath.Join(dataDir, stagedDir))
}

// ApplyStaged moves a staged backup into dataDir, which Toskar must not be
// using yet: what it replaces goes into a pre-restore-<time> folder. It
// reports whether a backup was staged, and that folder, empty when nothing
// was replaced.
func ApplyStaged(dataDir string, now time.Time) (applied bool, aside string, err error) {
	staged := filepath.Join(dataDir, stagedDir)
	if _, ok := Staged(dataDir); !ok {
		return false, "", nil
	}
	defer os.RemoveAll(staged)
	entries, err := os.ReadDir(staged)
	if err != nil {
		return false, "", err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Name() != stagedManifest {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	aside = filepath.Join(dataDir, "pre-restore-"+now.UTC().Format("20060102-150405"))
	moved := false
	for _, top := range names {
		olds := []string{top}
		if strings.HasSuffix(top, ".db") {
			olds = append(olds, top+"-wal", top+"-shm")
		}
		for _, old := range olds {
			src := filepath.Join(dataDir, old)
			if _, err := os.Lstat(src); err != nil {
				continue
			}
			if !moved {
				if err := os.Mkdir(aside, 0o700); err != nil {
					return true, "", err
				}
				moved = true
			}
			if err := os.Rename(src, filepath.Join(aside, old)); err != nil {
				return true, "", err
			}
		}
		if err := os.Rename(filepath.Join(staged, top), filepath.Join(dataDir, top)); err != nil {
			return true, "", err
		}
	}
	if !moved {
		aside = ""
	}
	return true, aside, nil
}

// nameDB gives an unpacked backup's database the name Toskar looks for. One
// from before the rename (#237), or kept elsewhere under another name, would
// otherwise lie beside a new install's own database, which Toskar opens.
func nameDB(dir string, m Manifest) error {
	if _, err := os.Stat(filepath.Join(dir, dbName)); err == nil {
		return nil
	}
	for _, name := range []string{m.DB, "yggdrasil.db"} {
		if name == "" || filepath.Base(name) != name {
			continue
		}
		err := os.Rename(filepath.Join(dir, name), filepath.Join(dir, dbName))
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func integrity(dbPath string) error {
	db, err := sql.Open("sqlite", "file:"+uriPath(dbPath)+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New(result)
	}
	return nil
}

// portableConfig clears the folder paths in a restored config.json, so on
// a new computer they point into its own data folder, not the old one's.
func portableConfig(file string) error {
	body, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal(body, &cfg); err != nil {
		return nil // leave a file it can't read as it is
	}
	for _, k := range []string{"data_dir", "db_path", "models_dir", "runtimes_dir", "logs_dir", "web_ui_dir"} {
		delete(cfg, k)
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, out, 0o600)
}
