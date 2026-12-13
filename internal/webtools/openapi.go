package webtools

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Spec is what Toskar reads from an OpenAPI description.
type Spec struct {
	Title      string `json:"title"`
	BaseURL    string `json:"base_url"`
	AuthHeader string `json:"auth_header,omitempty"`
	// AuthQuery is the query parameter the key goes in, for an API that
	// takes it in the address (#1593).
	AuthQuery  string      `json:"auth_query,omitempty"`
	Operations []Operation `json:"operations"`
}

type oaParam struct {
	Name        string         `yaml:"name"`
	In          string         `yaml:"in"`
	Description string         `yaml:"description"`
	Required    bool           `yaml:"required"`
	Schema      map[string]any `yaml:"schema"`
	Type        string         `yaml:"type"` // Swagger 2
	Ref         string         `yaml:"$ref"`
}

type oaOperation struct {
	OperationID string    `yaml:"operationId"`
	Summary     string    `yaml:"summary"`
	Description string    `yaml:"description"`
	Parameters  []oaParam `yaml:"parameters"`
	RequestBody struct {
		Required bool `yaml:"required"`
		Content  map[string]struct {
			Schema map[string]any `yaml:"schema"`
		} `yaml:"content"`
	} `yaml:"requestBody"`
}

type oaDoc struct {
	OpenAPI string `yaml:"openapi"`
	Swagger string `yaml:"swagger"`
	Info    struct {
		Title string `yaml:"title"`
	} `yaml:"info"`
	Servers []struct {
		URL string `yaml:"url"`
	} `yaml:"servers"`
	Host       string                          `yaml:"host"`
	BasePath   string                          `yaml:"basePath"`
	Schemes    []string                        `yaml:"schemes"`
	Paths      map[string]map[string]yaml.Node `yaml:"paths"`
	Components struct {
		Schemas         map[string]map[string]any `yaml:"schemas"`
		SecuritySchemes map[string]struct {
			Type   string `yaml:"type"`
			In     string `yaml:"in"`
			Name   string `yaml:"name"`
			Scheme string `yaml:"scheme"`
		} `yaml:"securitySchemes"`
	} `yaml:"components"`
}

var methods = []string{"get", "post", "put", "patch", "delete"}

// ParseOpenAPI reads an OpenAPI 3 or Swagger 2 description, in JSON or
// YAML (JSON is YAML), into operations.
func ParseOpenAPI(raw []byte) (Spec, error) {
	var doc oaDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Spec{}, errors.New("that isn't an OpenAPI description Toskar can read: " + err.Error())
	}
	if doc.OpenAPI == "" && doc.Swagger == "" {
		return Spec{}, errors.New("that isn't an OpenAPI description: it has no openapi or swagger version")
	}
	s := Spec{Title: strings.TrimSpace(doc.Info.Title)}
	switch {
	case len(doc.Servers) > 0:
		s.BaseURL = strings.TrimRight(doc.Servers[0].URL, "/")
	case doc.Host != "":
		scheme := "https"
		if len(doc.Schemes) > 0 {
			scheme = doc.Schemes[0]
		}
		s.BaseURL = scheme + "://" + doc.Host + strings.TrimRight(doc.BasePath, "/")
	}
	for _, sch := range doc.Components.SecuritySchemes {
		switch {
		case sch.Type == "apiKey" && sch.In == "header" && sch.Name != "":
			s.AuthHeader = sch.Name
		case sch.Type == "apiKey" && sch.In == "query" && sch.Name != "":
			s.AuthQuery = sch.Name
		case sch.Type == "http" || sch.Type == "oauth2":
			if s.AuthHeader == "" {
				s.AuthHeader = "Authorization"
			}
		}
	}
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		item := doc.Paths[p]
		var shared []oaParam
		if node, ok := item["parameters"]; ok {
			_ = node.Decode(&shared)
		}
		for _, m := range methods {
			node, ok := item[m]
			if !ok {
				continue
			}
			var o oaOperation
			if err := node.Decode(&o); err != nil {
				continue
			}
			op := Operation{ID: o.OperationID, Method: strings.ToUpper(m), Path: p, Summary: firstLine(o.Summary, o.Description), Description: firstLine(o.Description, "")}
			if op.ID == "" {
				op.ID = slug(m + " " + p)
			}
			for _, prm := range append(append([]oaParam{}, shared...), o.Parameters...) {
				if prm.Name == "" || (prm.In != "path" && prm.In != "query" && prm.In != "body") {
					continue
				}
				t := prm.Type
				if t == "" && prm.Schema != nil {
					t, _ = prm.Schema["type"].(string)
				}
				if prm.In == "body" { // Swagger 2
					op.Params = append(op.Params, Param{Name: "body", In: "body", Type: "object", Description: prm.Description, Required: prm.Required})
					continue
				}
				op.Params = append(op.Params, Param{Name: prm.Name, In: prm.In, Type: t, Description: firstLine(prm.Description, ""), Required: prm.Required || prm.In == "path"})
			}
			if media, ok := o.RequestBody.Content["application/json"]; ok {
				op.Params = append(op.Params, bodyParams(media.Schema, doc.Components.Schemas, o.RequestBody.Required)...)
			}
			s.Operations = append(s.Operations, op)
		}
	}
	if len(s.Operations) == 0 {
		return Spec{}, errors.New("the description has no operations")
	}
	if s.Title == "" {
		s.Title = "Web API"
	}
	return s, nil
}

// bodyParams are a JSON body's top-level properties, as arguments; a body
// without named properties is one "body" argument.
func bodyParams(schema map[string]any, defs map[string]map[string]any, required bool) []Param {
	if ref, _ := schema["$ref"].(string); ref != "" {
		schema = defs[ref[strings.LastIndex(ref, "/")+1:]]
	}
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 || len(props) > 20 {
		return []Param{{Name: "body", In: "body", Type: "object", Description: "the JSON body", Required: required}}
	}
	need := map[string]bool{}
	if list, ok := schema["required"].([]any); ok {
		for _, n := range list {
			if s, ok := n.(string); ok {
				need[s] = true
			}
		}
	}
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Param
	for _, n := range names {
		p, _ := props[n].(map[string]any)
		t, _ := p["type"].(string)
		d, _ := p["description"].(string)
		out = append(out, Param{Name: n, In: "body", Type: t, Description: firstLine(d, ""), Required: need[n]})
	}
	return out
}

func firstLine(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = strings.TrimSpace(fallback)
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return truncate(s, 300)
}

// Methods lists the HTTP methods an operation may have.
func Methods() []string {
	return []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
}
