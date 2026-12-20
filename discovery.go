package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdk "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"
)

type discovery interface {
	GetHostInfo(context.Context) (*runtimehost.HostInfo, error)
	ListLibraries(context.Context, string) ([]*pb.Library, error)
	ListInstalledPlugins(context.Context) ([]*pb.InstalledPlugin, error)
	ListLibraryMedia(context.Context, runtimehost.ListLibraryMediaRequest) (*runtimehost.ListLibraryMediaResponse, error)
}

func (p *plugin) host() discovery {
	if p.discovery != nil {
		return p.discovery
	}
	if h := sdk.Host(); h != nil {
		return h
	}
	return nil
}

// Resolve once per scan. Never forward the admin key to a redirected endpoint.
func (p *plugin) siloBase(ctx context.Context) (string, error) {
	if h := p.host(); h != nil {
		if info, err := h.GetHostInfo(ctx); err == nil && info != nil {
			base := info.InternalBaseURL
			if base == "" {
				if l := info.Listener(runtimehost.ListenerAPI); l != nil && l.Address != "" {
					base = "http://" + l.Address
				}
			}
			if base == "" && strings.HasPrefix(info.PublicBaseURL, "https://") {
				base = info.PublicBaseURL
			}
			if u, err := url.Parse(base); err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && !strings.ContainsAny(base, "?#") {
				return strings.TrimRight(base, "/"), nil
			}
		}
	}
	if old := p.config["silo_url"]; old != "" {
		return old, nil
	}
	return "", fmt.Errorf("Silo did not provide an API address. Check the server public HTTPS URL and restart the extension")
}

type inventory struct {
	Libraries, Peers []string
	Recent           []runtimehost.CatalogMediaItem
}

func (p *plugin) inventory(ctx context.Context) inventory {
	var result inventory
	h := p.host()
	if h == nil {
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	libs, _ := h.ListLibraries(ctx, "")
	for _, lib := range libs {
		if lib.GetName() != "" {
			result.Libraries = append(result.Libraries, lib.GetName())
		}
	}
	peers, _ := h.ListInstalledPlugins(ctx)
	for _, peer := range peers {
		id := peer.GetPluginId()
		if peer.GetEnabled() && (strings.Contains(id, "radarr") || strings.Contains(id, "sonarr") || strings.Contains(id, "arrproxy") || strings.HasSuffix(id, "-arr") || strings.HasSuffix(id, ".arr")) {
			result.Peers = append(result.Peers, id)
		}
	}
	recent, err := h.ListLibraryMedia(ctx, runtimehost.ListLibraryMediaRequest{Sort: "added_at", Descending: true, PageSize: 5})
	if err == nil && recent != nil {
		result.Recent = recent.Items
	}
	return result
}
