package main

import (
	"context"
	"fmt"
	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestReview(t *testing.T) {
	var played atomic.Bool
	var deletes atomic.Int32
	movie := `{"id":7,"tmdbId":123,"title":"Film","path":"/movies/Film"}`
	show := `{"id":4,"tvdbId":456,"title":"Show","path":"/tv/Show"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			if r.URL.Query().Get("deleteFiles") != "true" || r.Header.Get("X-Api-Key") != "test" || (r.URL.Path != "/api/v3/movie/7" && r.URL.Path != "/api/v3/series/4") {
				t.Error(r.URL)
			}
			deletes.Add(1)
			return
		}
		switch r.URL.Path {
		case "/api/v3/movie":
			fmt.Fprint(w, "["+movie+"]")
		case "/api/v3/series":
			fmt.Fprint(w, "["+show+"]")
		case "/api/v3/movie/7":
			fmt.Fprint(w, movie)
		case "/api/v3/series/4":
			fmt.Fprint(w, show)
		case "/api/v2/admin/catalog/items":
			if r.Header.Get("Authorization") != "Bearer test" {
				t.Error("missing auth")
			}
			if r.URL.Query().Get("cursor") == "" {
				fmt.Fprint(w, `{"items":[{"added_at":"2020-01-01T00:00:00Z","content_id":"m","title":"Film","type":"movie","tmdb_id":"123"}],"page":{"next_cursor":"next","has_more":true}}`)
			} else {
				fmt.Fprint(w, `{"items":[{"added_at":"2020-01-01T00:00:00Z","content_id":"s","title":"Show","type":"series","tvdb_id":"456"},{"added_at":"2020-01-01T00:00:00Z","content_id":"e","type":"episode","series_id":"s"}]}`)
			}
		case "/api/v2/admin/playback-history":
			if played.Load() {
				fmt.Fprint(w, `{"items":[{"media_item_id":"m"}]}`)
			} else {
				fmt.Fprint(w, `{"items":[{"ended_at":"2021-01-01T00:00:00Z","media_item_id":"e"},{"media_item_id":""}]}`)
			}
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	p := plugin{config: map[string]string{}, secret: "test"}
	for _, a := range []string{"silo", "radarr", "sonarr"} {
		p.config[a+"_url"] = server.URL
		p.config[a+"_key"] = "test"
	}
	delete(p.config, "silo_url")
	p.discovery = fakeHost{info: runtimehost.HostInfo{InternalBaseURL: server.URL}}
	ctx := context.Background()
	choices, err := p.browse(ctx, url.Values{"kind": {"movie"}})
	if err != nil || len(choices.Items) != 1 || choices.Items[0].Key != "movie:123" || choices.Next != "next" {
		t.Fatal(choices, err)
	}
	choices, err = p.browse(ctx, url.Values{"kind": {"series"}, "cursor": {"next"}})
	if err != nil || len(choices.Items) != 1 || choices.Items[0].Key != "series:456" {
		t.Fatal(choices, err)
	}
	rows, err := p.scan(ctx)
	if err != nil || len(rows) != 2 || rows[0].Played || !rows[1].Played {
		t.Fatal(rows, err)
	}
	q := &pb.HandleHTTPRequest{Method: "GET", Path: "/cleanup"}
	if res, _ := p.Handle(ctx, q); res.StatusCode != 403 {
		t.Fatal("admin required")
	}
	q.Headers = map[string]string{"X-Silo-User-Role": "admin"}
	if res, err := p.Handle(ctx, q); err != nil || res.StatusCode != 200 {
		t.Fatal(err)
	}
	q.Method = "POST"
	q.Body = []byte("token=" + rows[0].Token)
	if _, err = p.run(ctx, q); err == nil {
		t.Fatal("missing confirmation")
	}
	played.Store(true)
	q.Body = append(q.Body, []byte("&confirm=DELETE")...)
	if _, err = p.run(ctx, q); err == nil || deletes.Load() != 0 {
		t.Fatal("stale confirmation")
	}
	played.Store(false)
	for _, r := range rows {
		q.Body = []byte("token=" + r.Token + "&confirm=DELETE")
		if _, err = p.run(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if deletes.Load() != 2 {
		t.Fatal(deletes.Load())
	}

	task := &pb.RunScheduledTaskRequest{TaskKey: "plugin:7:retention"}
	p.config["rules"] = `[{"kind":"movie","days":30,"activity":"never"},{"kind":"series","days":60,"activity":"played"}]`
	report, err := p.Run(ctx, task)
	if err != nil || len(report.Output.AsMap()["titles"].([]any)) != 2 || deletes.Load() != 2 {
		t.Fatal(report, err)
	}
	p.config["mode"] = "DELETE"
	if _, err = p.Run(ctx, task); err != nil || deletes.Load() != 4 {
		t.Fatal(err, deletes.Load())
	}
	p.config["rules"] = "[]"
	p.native = nativeSettings{"limit": 1.0, "movie_enabled": true, "series_enabled": true, "series_activity": "played"}
	if _, err = p.Run(ctx, task); err != nil || deletes.Load() != 5 {
		t.Fatal(err, deletes.Load())
	}
	p.config["protected"] = `{"movie:123":"Film","series:456":"Show"}`
	if _, err = p.Run(ctx, task); err != nil || deletes.Load() != 5 {
		t.Fatal("protected scheduled deletion", err)
	}
	if _, err = p.run(ctx, q); err == nil || deletes.Load() != 5 {
		t.Fatal("stale manual deletion")
	}
	p.config["rules"] = `[{"kind":"movie","days":0,"activity":"any"}]`
	if _, err = p.Run(ctx, task); err == nil || deletes.Load() != 5 {
		t.Fatal("invalid rule allowed")
	}
}
func TestCutoff(t *testing.T) {
	now := time.Now()
	old := now.Add(-90 * 24 * time.Hour)
	p := plugin{config: map[string]string{"rules": `[{"kind":"series","days":90,"activity":"any","title":"show"},{"kind":"series","days":365,"activity":"played","exclude_ids":["10"]}]`}}
	rows := []row{{Kind: "series", Title: "SHOW", Added: old, Target: target{Path: "/tv/Show"}}}
	check := func(want bool) {
		t.Helper()
		if _, err := p.evaluate(rows, now); err != nil || (rows[0].Reason != "") != want {
			t.Fatal(rows, err)
		}
	}
	check(true)
	rows[0].Played = true
	rows[0].Last = old.Add(time.Second)
	check(false)
	rows[0].Last = old
	check(true)
	rows[0].External = "10"
	check(false)
	rows[0].External = "11"
	rows[0].Added = now
	check(false)
	rows[0].Added = time.Time{}
	check(false)
}
