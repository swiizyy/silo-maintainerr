package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strings"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdk "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
)

type protections map[string]string

var protectionKey = regexp.MustCompile("^(movie|series):[1-9][0-9]*$")

// Before the first save, collect exclusions from all old rules, even disabled ones.
func (p *plugin) protections() (protections, error) {
	result := protections{}
	if raw := p.config["protected"]; raw != "" {
		if json.Unmarshal([]byte(raw), &result) != nil || result == nil {
			return nil, fmt.Errorf("invalid protection settings")
		}
	} else {
		rules, err := p.advancedRules()
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			for _, id := range r.Exclude {
				result[r.Kind+":"+id] = ""
			}
		}
		for _, kind := range []string{"movie", "series"} {
			if val, ok := p.native[kind+"_exclude"]; ok {
				text, valid := val.(string)
				if !valid {
					return nil, fmt.Errorf("invalid legacy exclusions")
				}
				for _, id := range strings.Fields(strings.ReplaceAll(text, ",", " ")) {
					result[kind+":"+id] = ""
				}
			}
		}
	}
	for k := range result {
		if !protectionKey.MatchString(k) {
			return nil, fmt.Errorf("invalid protected title identifier")
		}
	}
	return result, nil
}

func (p *plugin) persist(ctx context.Context, raw string, keep protections) error {
	w := p.store
	if w == nil {
		host := sdk.Host()
		if host == nil {
			return fmt.Errorf("Silo configuration service unavailable")
		}
		w = host
	}
	b, err := json.Marshal(keep)
	if err != nil {
		return err
	}
	if err = w.SetGlobalConfigEntry(ctx, "retention", map[string]any{"rules": raw, "mode": p.config["mode"], "protected": string(b)}); err != nil {
		return fmt.Errorf("Silo could not confirm the save. Reload to verify your settings")
	}
	p.config["protected"] = string(b)
	p.config["rules"] = raw
	return nil
}

type choice struct {
	Key, Title, Poster string
	Year               int
}
type pickerPage struct {
	Items []choice
	Next  string
}

func (p *plugin) browse(ctx context.Context, f url.Values) (pickerPage, error) {
	kind := f.Get("kind")
	var out pickerPage
	if kind != "movie" && kind != "series" {
		return out, fmt.Errorf("invalid media type")
	}
	base, err := p.siloBase(ctx)
	if err != nil {
		return out, err
	}
	cfg := maps.Clone(p.config)
	cfg["silo_url"] = base
	reader := plugin{config: cfg}
	var data struct {
		Items []item
		Page  struct {
			Next string `json:"next_cursor"`
			More bool   `json:"has_more"`
		}
	}
	path := "/api/v2/admin/catalog/items?limit=200&type=" + kind + "&cursor=" + url.QueryEscape(f.Get("cursor"))
	if err = reader.call(ctx, "silo", "GET", path, &data); err != nil {
		return out, err
	}
	if data.Items == nil || data.Page.More && data.Page.Next == "" {
		return out, fmt.Errorf("incomplete Silo catalog")
	}
	for _, i := range data.Items {
		if i.Type != kind {
			continue
		}
		id := i.TMDB
		if kind == "series" {
			id = i.TVDB
		}
		key := kind + ":" + id
		if !protectionKey.MatchString(key) {
			key = ""
		}
		poster := ""
		if strings.HasPrefix(i.Poster, "/api/") && !strings.Contains(i.Poster, "\\") {
			poster = i.Poster
		}
		out.Items = append(out.Items, choice{key, i.Title, poster, i.Year})
	}
	out.Next = data.Page.Next
	return out, nil
}

func (p *plugin) picker(ctx context.Context, f url.Values) *pb.HandleHTTPResponse {
	if f.Get("action") == "browse" {
		p.mu.RLock()
		defer p.mu.RUnlock()
	} else {
		p.mu.Lock()
		defer p.mu.Unlock()
	}
	respond := func(code int32, data any) *pb.HandleHTTPResponse {
		b, _ := json.Marshal(data)
		return &pb.HandleHTTPResponse{StatusCode: code, Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"}, Body: b}
	}
	if f.Get("revision") != p.revision() {
		return respond(409, "Les réglages ont changé. Recharge la page.")
	}
	if f.Get("action") == "browse" {
		data, err := p.browse(ctx, f)
		if err != nil {
			return respond(502, err.Error())
		}
		return respond(200, data)
	}
	keep, err := p.protections()
	if err != nil {
		return respond(400, err.Error())
	}
	var changes map[string]*string
	if json.Unmarshal([]byte(f.Get("changes")), &changes) != nil || len(changes) == 0 {
		return respond(400, "Sélection invalide")
	}
	for key, label := range changes {
		if !protectionKey.MatchString(key) {
			return respond(400, "Titre invalide")
		}
		if label == nil {
			if f.Get("release") != "yes" {
				return respond(400, "Confirmation requise")
			}
			delete(keep, key)
		} else {
			keep[key] = *label
		}
	}
	if err = p.persist(ctx, p.config["rules"], keep); err != nil {
		return respond(502, err.Error())
	}
	return respond(200, true)
}
