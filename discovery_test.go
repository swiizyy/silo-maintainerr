package main

import (
	"context"
	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"
	"google.golang.org/protobuf/types/known/structpb"
	"testing"
)

type fakeHost struct{ info runtimehost.HostInfo }

func (h fakeHost) GetHostInfo(context.Context) (*runtimehost.HostInfo, error) { return &h.info, nil }
func (fakeHost) ListLibraries(context.Context, string) ([]*pb.Library, error) {
	return []*pb.Library{{Name: "Films"}}, nil
}
func (fakeHost) ListInstalledPlugins(context.Context) ([]*pb.InstalledPlugin, error) {
	return []*pb.InstalledPlugin{{PluginId: "silo.requests.arr", Enabled: true}, {PluginId: "disabled.arr"}}, nil
}
func (fakeHost) ListLibraryMedia(context.Context, runtimehost.ListLibraryMediaRequest) (*runtimehost.ListLibraryMediaResponse, error) {
	return &runtimehost.ListLibraryMediaResponse{Items: []runtimehost.CatalogMediaItem{{Title: "Film", ExternalID: "123"}}}, nil
}

func TestDiscovery(t *testing.T) {
	ctx := context.Background()
	h := &fakeHost{}
	p := plugin{discovery: h}
	if _, err := p.siloBase(ctx); err == nil {
		t.Fatal("missing host should fail")
	}
	config, _ := structpb.NewStruct(map[string]any{"silo_url": "https://legacy/"})
	retention, _ := structpb.NewStruct(map[string]any{"rules": `[{"kind":"movie","activity":"any","days":90}]`, "mode": "DELETE"})
	if err := p.configure(ctx, []*pb.ConfigEntry{{Key: "connections", Value: config}, {Key: "retention", Value: retention}}); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		if got, err := p.siloBase(ctx); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	check("https://legacy")
	h.info.PublicBaseURL = "https://public/silo/"
	check("https://public/silo")
	h.info.Listeners = []runtimehost.HostListener{{Name: "api", Address: "127.0.0.1:8080"}}
	check("http://127.0.0.1:8080")
	h.info.InternalBaseURL = "http://localhost:9000/"
	check("http://localhost:9000")
	v, err := p.library(ctx, nil)
	if err != nil || !v.Live || len(v.Rules) != 1 || len(v.Inventory.Peers) != 1 || len(v.Inventory.Recent) != 1 || len(v.Inventory.Libraries) != 1 || len(v.Rows) != 0 {
		t.Fatal(v, err)
	}
}
