package main

import (
	"context"
	"net/url"
	"testing"
	"time"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestGlobalExclusions(t *testing.T) {
	ctx := context.Background()
	w := &fakeWriter{}
	p := plugin{config: map[string]string{"mode": "DELETE", "rules": `[{"kind":"series","days":1,"activity":"any","exclude_ids":["1"]}]`}, native: nativeSettings{"movie_enabled": false, "movie_exclude": "1"}, secret: "test", store: w}
	keep, err := p.protections()
	if err != nil || len(keep) != 2 {
		t.Fatal(keep, err)
	}
	if err = p.remove(ctx, row{Kind: "movie", External: "1"}); err == nil || err.Error() != "protected title: remove its protection first" {
		t.Fatal(err)
	}
	f := url.Values{"action": {"protect"}, "revision": {p.revision()}, "changes": {`{"series:2":"Series","movie:3":"Film","series:1":null}`}}
	if p.picker(ctx, f).StatusCode != 400 || w.saved != nil {
		t.Fatal("unconfirmed release")
	}
	f.Set("release", "yes")
	if p.picker(ctx, f).StatusCode != 200 || w.saved["mode"] != "DELETE" {
		t.Fatal(w.saved)
	}
	if p.picker(ctx, f).StatusCode != 409 {
		t.Fatal("stale revision accepted")
	}
	saved, _ := structpb.NewStruct(w.saved)
	p.configure(ctx, []*pb.ConfigEntry{{Key: "retention", Value: saved}})
	keep, err = p.protections()
	if err != nil || len(keep) != 3 || keep["movie:3"] != "Film" {
		t.Fatal(keep, err)
	}
	rows := []row{{Kind: "series", External: "1"}, {Kind: "series", External: "2"}}
	for i := range rows {
		rows[i].Added = time.Now().Add(-48 * time.Hour)
		rows[i].Target.Path = "/library"
	}
	if _, err = p.evaluate(rows, time.Now()); err != nil || rows[0].Reason == "" || rows[1].Reason != "" || !rows[1].Protected {
		t.Fatal(rows, err)
	}
}
