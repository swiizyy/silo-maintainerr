package main

import (
	"context"
	"testing"
	"time"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestHybridRules(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	old := now.Add(-200 * 24 * time.Hour)
	p := plugin{}
	settings, _ := structpb.NewStruct(map[string]any{"movie_enabled": true, "movie_exclude": "1, 2", "series_enabled": true, "series_activity": "played", "series_days": 120, "limit": 2})
	retention, _ := structpb.NewStruct(map[string]any{"rules": `[{"kind":"movie","days":30,"activity":"any","title":"Film","exclude_ids":["3"]}]`})
	if err := p.configure(ctx, []*pb.ConfigEntry{{Key: "native", Value: settings}, {Key: "retention", Value: retention}}); err != nil {
		t.Fatal(err)
	}
	rows := []row{
		{Kind: "movie", Title: "Film", External: "1"},
		{Kind: "movie", External: "3"},
		{Kind: "movie", External: "4"},
		{Kind: "series", Played: true, Last: old},
		{Kind: "series", Played: true, Last: now},
		{Kind: "movie", Title: "Film", External: "5"},
	}
	for i := range rows {
		rows[i].Added = old
		rows[i].Target.Path = "/library"
	}
	summary, err := p.evaluate(rows, now)
	if err != nil || summary != "Preview only · 3 matches" {
		t.Fatal(summary, err)
	}
	for i, want := range []bool{false, false, true, true, false, true} {
		if (rows[i].Reason != "") != want {
			t.Fatal(i, rows[i])
		}
	}
	v, err := p.library(ctx, nil)
	if err != nil || len(v.Native) != 2 || v.Native[0].Days != 90 || v.Native[1].Days != 120 || len(v.Rules) != 1 || v.Limit != 2 {
		t.Fatal(v, err)
	}
	for key, value := range map[string]any{"movie_exclude": "bad", "movie_days": 0.0, "series_activity": "other", "limit": 6.0} {
		prev := p.native[key]
		p.native[key] = value
		if _, err := p.rules(); err == nil {
			t.Fatal(key)
		}
		if prev == nil {
			delete(p.native, key)
		} else {
			p.native[key] = prev
		}
	}
}
