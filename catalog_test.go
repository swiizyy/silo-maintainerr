package main

import (
	"encoding/json"
	"os"
	"testing"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdkmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	"google.golang.org/protobuf/proto"
)

func TestCatalog(t *testing.T) {
	var index struct {
		Plugins []struct{ Manifest *pb.PluginManifest }
	}
	b, err := os.ReadFile("catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	// Silo reads the repository index with encoding/json, not protojson.
	if err = json.Unmarshal(b, &index); err != nil {
		t.Fatal(err)
	}
	m := index.Plugins[0].Manifest
	if err = sdkmanifest.Validate(m); err != nil {
		t.Fatal(err)
	}
	want, err := sdkmanifest.Load(manifest)
	if err != nil {
		t.Fatal(err)
	}
	want.Checksum = ""
	if len(want.SupportedPlatforms) == 0 {
		t.Fatal("installer requires supported_platforms")
	}
	if !proto.Equal(want, m) {
		t.Fatal("catalog differs from plugin manifest")
	}
}
