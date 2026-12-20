package main

import (
	"context"
	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"net/url"
	"testing"
)

type fakeWriter struct{ saved map[string]any }

func (w *fakeWriter) SetGlobalConfigEntry(_ context.Context, key string, value map[string]any) error {
	if key != "retention" {
		panic(key)
	}
	w.saved = value
	return nil
}
func TestBuilder(t *testing.T) {
	w := &fakeWriter{}
	p := &plugin{native: nativeSettings{"movie_enabled": true}, secret: "test", store: w, config: map[string]string{"mode": "DELETE"}}
	f := url.Values{"action": {"preview"}, "media": {"series"}, "play": {"played"}, "days": {"45"}, "title": {"Example"}, "protect": {"123, 456"}, "revision": {p.revision()}}
	submit := func() (view, error) {
		return p.run(context.Background(), &pb.HandleHTTPRequest{Method: "POST", Body: []byte(f.Encode())})
	}
	v, err := submit()
	if err != nil || !v.Draft || len(v.Rules) != 1 || w.saved != nil || p.config["rules"] != "" {
		t.Fatal(v, err)
	}
	f.Set("action", "save")
	if _, err = submit(); err == nil {
		t.Fatal("missing confirmation")
	}
	f.Set("apply", "yes")
	f.Set("days", "0")
	if _, err = submit(); err == nil || w.saved != nil {
		t.Fatal("invalid rule persisted")
	}
	f.Set("days", "45")
	v, err = submit()
	if err != nil || !v.Saved || w.saved["mode"] != "DELETE" || w.saved["rules"] != p.config["rules"] || len(v.Rules[0].Exclude) != 2 {
		t.Fatal(v, err)
	}
	if _, err = submit(); err == nil {
		t.Fatal("stale revision accepted")
	}
	f = url.Values{"action": {"save"}, "revision": {p.revision()}, "apply": {"yes"}, "empty": {"yes"}}
	if _, err = submit(); err != nil || p.config["rules"] != "[]" || p.native["movie_enabled"] != true {
		t.Fatal(err)
	}
}
