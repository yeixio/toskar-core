package app

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A person's own voice chat avatar (#1477): one SVG, kept in the data
// folder per person and removed with them. Parts named body, eye-left,
// eye-right and mouth move like the built-in characters' do; a picture
// without them shows still.

// OwnAvatarID is the voice_avatar choice that shows the person's own.
const OwnAvatarID = "own"

// ownAvatarMax is the most an avatar file may be.
const ownAvatarMax = 200 << 10

// settingAvatarUploads is whether Members may add their own avatar; on
// until an Admin turns it off. Admins always may.
const settingAvatarUploads = "avatar_uploads"

func (a *App) ownAvatarPath(personID string) string {
	if a.Config == nil {
		return ""
	}
	if personID == "" {
		personID = auth.OwnerID
	}
	return filepath.Join(a.Config.Get().DataDir, "voice", "avatars", filepath.Base(personID)+".svg")
}

// OwnAvatar is ctx's person's own avatar, cleaned SVG.
func (a *App) OwnAvatar(ctx context.Context) ([]byte, bool) {
	path := a.ownAvatarPath(auth.PersonID(ctx))
	if path == "" {
		return nil, false
	}
	b, err := os.ReadFile(path)
	return b, err == nil && len(b) > 0
}

// avatarUploadsOn reports whether ctx's person may add their own avatar.
func (a *App) avatarUploadsOn(ctx context.Context) bool {
	if auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin) || a.Settings == nil {
		return true
	}
	on, _ := a.Settings.GetBool(ctx, settingAvatarUploads, true)
	return on
}

// SetOwnAvatar cleans an SVG and keeps it as ctx's person's own avatar,
// and shows it in voice chat. removed counts the parts it left out, such as
// a script or a link to another site.
func (a *App) SetOwnAvatar(ctx context.Context, svg []byte) (removed int, err error) {
	if !a.avatarUploadsOn(ctx) {
		return 0, contracts.Errorf("AVATAR_UPLOADS_OFF", nil, "An Admin has turned off adding your own avatar.")
	}
	clean, removed, err := cleanAvatarSVG(svg)
	if err != nil {
		return 0, contracts.Errorf("INVALID_AVATAR", nil, "That picture can't be used: %v. Send an SVG file of at most 200 KB.", err)
	}
	path := a.ownAvatarPath(auth.PersonID(ctx))
	if path == "" {
		return 0, errors.New("no data folder")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, clean, 0o600); err != nil {
		return 0, err
	}
	return removed, a.setPersonal(ctx, settingVoiceAvatar, OwnAvatarID)
}

// ForgetOwnAvatar removes ctx's person's own avatar; voice chat goes back
// to the default character if it showed it.
func (a *App) ForgetOwnAvatar(ctx context.Context) error {
	path := a.ownAvatarPath(auth.PersonID(ctx))
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if a.personalString(ctx, settingVoiceAvatar, "") == OwnAvatarID {
		return a.setPersonal(ctx, settingVoiceAvatar, DefaultVoiceAvatar)
	}
	return nil
}

// What an avatar may hold: plain shapes, paths, gradients, clipping and
// embedded pictures. Anything else, with what's inside it, is left out.
var avatarElements = map[string]bool{
	"svg": true, "g": true, "defs": true, "path": true, "circle": true, "ellipse": true, "rect": true,
	"line": true, "polyline": true, "polygon": true, "linearGradient": true, "radialGradient": true,
	"stop": true, "clipPath": true, "mask": true, "image": true, "use": true, "title": true, "desc": true,
}

var avatarAttrs = map[string]bool{
	"id": true, "viewBox": true, "width": true, "height": true, "x": true, "y": true, "d": true,
	"cx": true, "cy": true, "r": true, "rx": true, "ry": true, "x1": true, "y1": true, "x2": true, "y2": true,
	"fx": true, "fy": true, "points": true, "transform": true, "fill": true, "fill-opacity": true,
	"fill-rule": true, "clip-rule": true, "stroke": true, "stroke-width": true, "stroke-opacity": true,
	"stroke-linecap": true, "stroke-linejoin": true, "stroke-dasharray": true, "opacity": true,
	"offset": true, "stop-color": true, "stop-opacity": true, "gradientUnits": true,
	"gradientTransform": true, "spreadMethod": true, "clip-path": true, "mask": true,
	"preserveAspectRatio": true, "href": true, "display": true, "visibility": true,
}

var (
	avatarURL     = regexp.MustCompile(`(?i)url\(\s*([^)]*)\)`)
	avatarPicture = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,[A-Za-z0-9+/=\s]+$`)
)

// cleanAvatarSVG keeps only what avatarElements and avatarAttrs allow, links
// only to parts of the same picture, and pictures only embedded as PNG, JPEG
// or WebP. removed counts the elements it left out, such as a script;
// attributes drawing apps add for themselves go quietly.
func cleanAvatarSVG(in []byte) (out []byte, removed int, err error) {
	if len(in) > ownAvatarMax {
		return nil, 0, fmt.Errorf("it's %d KB, more than 200 KB", len(in)>>10)
	}
	dec := xml.NewDecoder(bytes.NewReader(in))
	dec.Strict = true
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	skip, depth, root := 0, 0, false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, fmt.Errorf("it isn't readable SVG (%v)", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if skip > 0 {
				skip++
				continue
			}
			name := t.Name.Local
			if depth == 1 {
				if name != "svg" {
					return nil, 0, errors.New("it isn't an SVG picture")
				}
				root = true
			}
			if !avatarElements[name] || (t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg") {
				removed++
				skip = 1
				continue
			}
			el := xml.StartElement{Name: xml.Name{Local: name}}
			hasViewBox, w, h := false, "", ""
			for _, at := range t.Attr {
				key := at.Name.Local
				if at.Name.Space == "xmlns" || key == "xmlns" {
					continue
				}
				if key == "style" {
					if css := avatarStyle(at.Value); css != "" {
						el.Attr = append(el.Attr, xml.Attr{Name: xml.Name{Local: "style"}, Value: css})
					}
					continue
				}
				if !avatarAttrs[key] || !avatarValueOK(name, key, at.Value) {
					continue
				}
				switch key {
				case "viewBox":
					hasViewBox = true
				case "width":
					w = at.Value
				case "height":
					h = at.Value
				}
				el.Attr = append(el.Attr, xml.Attr{Name: xml.Name{Local: key}, Value: at.Value})
			}
			if depth == 1 {
				el.Attr = append([]xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: "http://www.w3.org/2000/svg"}}, el.Attr...)
				if !hasViewBox {
					if w == "" || h == "" || strings.ContainsAny(w+h, "%") {
						return nil, 0, errors.New("it has no viewBox, so Toskar can't tell its size")
					}
					el.Attr = append(el.Attr, xml.Attr{Name: xml.Name{Local: "viewBox"}, Value: "0 0 " + strings.TrimSuffix(w, "px") + " " + strings.TrimSuffix(h, "px")})
				}
			}
			if err := enc.EncodeToken(el); err != nil {
				return nil, 0, err
			}
		case xml.EndElement:
			depth--
			if skip > 0 {
				skip--
				continue
			}
			if err := enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: t.Name.Local}}); err != nil {
				return nil, 0, err
			}
		case xml.CharData:
			if skip == 0 && depth > 0 {
				if err := enc.EncodeToken(t.Copy()); err != nil {
					return nil, 0, err
				}
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
			// Left out: comments, <?xml?>, and doctypes with their entities.
		}
	}
	if !root {
		return nil, 0, errors.New("it isn't an SVG picture")
	}
	if err := enc.Flush(); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), removed, nil
}

// avatarValueOK reports a value that reaches nothing outside the picture.
func avatarValueOK(element, key, v string) bool {
	low := strings.ToLower(v)
	if strings.Contains(low, "javascript:") || strings.Contains(low, "expression(") || strings.Contains(low, "<") {
		return false
	}
	for _, m := range avatarURL.FindAllStringSubmatch(v, -1) {
		ref := strings.Trim(strings.TrimSpace(m[1]), `"'`)
		if !strings.HasPrefix(ref, "#") {
			return false
		}
	}
	if key == "href" {
		if element == "image" {
			return avatarPicture.MatchString(v)
		}
		return strings.HasPrefix(v, "#")
	}
	return true
}

// avatarStyle keeps the drawing properties of a style attribute, as drawing
// apps write fills and strokes there.
func avatarStyle(css string) string {
	var kept []string
	for _, decl := range strings.Split(css, ";") {
		k, v, ok := strings.Cut(decl, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || k == "style" || k == "href" || !avatarAttrs[k] || !avatarValueOK("", k, v) {
			continue
		}
		kept = append(kept, k+":"+v)
	}
	return strings.Join(kept, ";")
}
