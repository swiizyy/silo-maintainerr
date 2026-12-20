package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdk "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
)

//go:embed manifest.json
var manifest []byte

//go:embed cleanup.html
var html string
var page = template.Must(template.New("library").Parse(html))

type plugin struct {
	native    nativeSettings
	discovery discovery
	mu        sync.RWMutex
	store     writer
	pb.UnimplementedHttpRoutesServer
	pb.UnimplementedScheduledTaskServer
	config map[string]string
	secret string
}

func main() {
	p := &plugin{secret: rand.Text()}
	sdk.ServeManifestWithOptions(manifest, "0.6.0", sdk.CapabilityServers{HttpRoutes: p, ScheduledTask: p}, sdk.WithConfigure(p.configure))
}
func (p *plugin) configure(_ context.Context, entries []*pb.ConfigEntry) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.config = map[string]string{}
	p.native = nil
	for _, e := range entries {
		if e.Key == "native" {
			p.native = e.Value.AsMap()
			continue
		}
		if e.Key == "connections" || e.Key == "retention" {
			for k, v := range e.Value.GetFields() {
				p.config[k] = strings.TrimSpace(v.GetStringValue())
				if strings.HasSuffix(k, "_url") {
					p.config[k] = strings.TrimRight(p.config[k], "/")
				}
			}
		}
	}
	return nil
}

var client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (p *plugin) call(ctx context.Context, app, method, path string, out any) error {
	base, key := p.config[app+"_url"], p.config[app+"_key"]
	r, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil || key == "" || r.URL.Host == "" || r.URL.User != nil || strings.ContainsAny(base, "?#") {
		return fmt.Errorf("check %s URL and API key", app)
	}
	if app == "silo" {
		r.Header.Set("Authorization", "Bearer "+key)
	} else {
		r.Header.Set("X-Api-Key", key)
	}
	res, err := client.Do(r)
	if err != nil {
		return fmt.Errorf("%s request failed, check connectivity and refresh before retrying", app)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s returned HTTP %d", app, res.StatusCode)
	}
	if out != nil {
		b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
		if err != nil || json.Unmarshal(b, out) != nil {
			return fmt.Errorf("invalid %s response", app)
		}
	}
	return nil
}

type item struct {
	Year        int
	Poster      string    `json:"poster_url"`
	Added       time.Time `json:"added_at"`
	Ended       time.Time `json:"ended_at"`
	ID          string    `json:"content_id"`
	Parent      string    `json:"series_id"`
	Media       string    `json:"media_item_id"`
	TMDB        string    `json:"tmdb_id"`
	TVDB        string    `json:"tvdb_id"`
	Type, Title string
}

func (p *plugin) each(ctx context.Context, path string, visit func(item) error) error {
	cursor := ""
	seen := map[string]bool{}
	for {
		var data struct {
			Items []item
			Page  struct {
				More bool   `json:"has_more"`
				Next string `json:"next_cursor"`
			}
		}
		if err := p.call(ctx, "silo", "GET", "/api/v2/admin/"+path+"?limit=200&cursor="+url.QueryEscape(cursor), &data); err != nil {
			return err
		}
		if data.Items == nil {
			return fmt.Errorf("missing Silo items")
		}
		for _, i := range data.Items {
			if err := visit(i); err != nil {
				return err
			}
		}
		cursor = data.Page.Next
		if !data.Page.More && cursor == "" {
			return nil
		}
		if cursor == "" || seen[cursor] {
			return fmt.Errorf("invalid Silo pagination")
		}
		seen[cursor] = true
	}
}

type target struct {
	ID, TmdbId, TvdbId int
	Title, Path        string
}
type row struct {
	Protected                           bool
	Added, Last                         time.Time
	Unknown                             bool
	Reason                              string
	App, Kind, Title, External, Content string
	Target                              target
	Played                              bool
	Token                               string
}

func (p *plugin) scan(ctx context.Context) ([]row, error) {
	if p.config["silo_key"] == "" {
		return nil, fmt.Errorf("add a Silo API key to read playback history")
	}
	base, err := p.siloBase(ctx)
	if err != nil {
		return nil, err
	}
	cfg := maps.Clone(p.config)
	cfg["silo_url"] = base
	p = &plugin{config: cfg, secret: p.secret}
	targets := map[string][]target{}
	for app, kind := range map[string]string{"radarr": "movie", "sonarr": "series"} {
		if p.config[app+"_url"] == "" && p.config[app+"_key"] == "" {
			continue
		}
		var list []target
		if err := p.call(ctx, app, "GET", "/api/v3/"+kind, &list); err != nil {
			return nil, err
		}
		for _, t := range list {
			id := t.TmdbId
			if kind == "series" {
				id = t.TvdbId
			}
			if id > 0 && t.ID > 0 {
				k := fmt.Sprint(kind, id)
				targets[k] = append(targets[k], t)
			}
		}
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("configure Radarr or Sonarr with a populated library")
	}
	activity := map[string]timeline{}
	parents := map[string]string{}
	rows := map[string]row{}
	duplicate := map[string]bool{}
	err = p.each(ctx, "catalog/items", func(i item) error {
		if i.ID == "" {
			return fmt.Errorf("missing catalog ID")
		}
		if i.Type == "episode" {
			parents[i.ID] = i.Parent
			record(activity, i.Parent, i.Added, false)
			return nil
		}
		record(activity, i.ID, i.Added, false)
		app, id := "radarr", i.TMDB
		if i.Type == "series" {
			app, id = "sonarr", i.TVDB
		}
		key := i.Type + id
		if ts := targets[key]; len(ts) == 1 {
			_, duplicate[key] = rows[key]
			rows[key] = row{App: app, Kind: i.Type, Title: i.Title, External: id, Content: i.ID, Target: ts[0]}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = p.each(ctx, "playback-history", func(i item) error {
		if i.Media == "" {
			return nil // Silo also logs unattributed attempts.
		}
		record(activity, i.Media, i.Ended, true)
		record(activity, parents[i.Media], i.Ended, true)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var result []row
	for k, r := range rows {
		if duplicate[k] {
			continue
		}
		a := activity[r.Content]
		r.Added, r.Last, r.Played, r.Unknown = a.added, a.last, a.played, a.unknown
		mac := hmac.New(sha256.New, []byte(p.secret))
		json.NewEncoder(mac).Encode(r)
		r.Token = fmt.Sprintf("%x", mac.Sum(nil))
		result = append(result, r)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Title < result[j].Title })
	return result, nil
}

type view struct {
	Protected          protections
	Native             []rule
	Limit              int
	Inventory          inventory
	Rules              []rule
	Revision, Warning  string
	Live, Draft, Saved bool
	Policy             string
	Rows               []row
	Message            string
}

func (p *plugin) run(ctx context.Context, q *pb.HandleHTTPRequest) (view, error) {
	form, err := url.ParseQuery(string(q.Body))
	if q.Method == "POST" && err == nil && form.Has("action") {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.library(ctx, form)
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if q.Method == "GET" {
		return p.library(ctx, nil)
	}
	rows, err := p.scan(ctx)
	if err != nil {
		return view{}, err
	}
	if err == nil && q.Method == "POST" && form.Get("confirm") == "DELETE" {
		for _, r := range rows {
			if r.Token != form.Get("token") {
				continue
			}
			if err := p.remove(ctx, r); err != nil {
				return view{}, err
			}
			return view{Message: r.App + " accepted removal of " + r.Target.Title + " and its files."}, nil
		}
	}
	return view{}, fmt.Errorf("confirmation invalid or library changed. Refresh and review again")
}
func (p *plugin) Handle(ctx context.Context, q *pb.HandleHTTPRequest) (*pb.HandleHTTPResponse, error) {
	if q.Headers["X-Silo-User-Role"] != "admin" || q.Path != "/cleanup" {
		return &pb.HandleHTTPResponse{StatusCode: 403}, nil
	}
	if q.Method == "POST" {
		if f, e := url.ParseQuery(string(q.Body)); e == nil && (f.Get("action") == "browse" || f.Get("action") == "protect") {
			return p.picker(ctx, f), nil
		}
	}
	v, err := p.run(ctx, q)
	if err != nil {
		v.Message = err.Error()
	}
	var b bytes.Buffer
	if err := page.Execute(&b, v); err != nil {
		return nil, err
	}
	return &pb.HandleHTTPResponse{StatusCode: 200, Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"}, Body: b.Bytes()}, nil
}
