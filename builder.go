package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strings"
	"time"

	sdk "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
)

type writer interface {
	SetGlobalConfigEntry(context.Context, string, map[string]any) error
}

func (p *plugin) revision() string {
	h := hmac.New(sha256.New, []byte(p.secret))
	json.NewEncoder(h).Encode([]any{"builder", p.config["rules"], p.config["mode"], p.native})
	return fmt.Sprintf("%x", h.Sum(nil))
}

var externalID = regexp.MustCompile("^[1-9][0-9]*$")

func parseCards(f url.Values) (string, error) {
	count := len(f["media"])
	for _, key := range []string{"days", "play", "title", "protect"} {
		if len(f[key]) != count {
			return "", fmt.Errorf("incomplete rule form")
		}
	}
	if count == 0 && f.Get("empty") != "yes" {
		return "", fmt.Errorf("confirm clearing the rules")
	}
	rules := make([]rule, count)
	for i, kind := range f["media"] {
		r := rule{Kind: kind, Activity: f["play"][i], Title: f["title"][i]}
		if err := json.Unmarshal([]byte(f["days"][i]), &r.Days); err != nil {
			return "", fmt.Errorf("invalid days in rule %d", i+1)
		}
		for _, id := range strings.Fields(strings.ReplaceAll(f["protect"][i], ",", " ")) {
			if !externalID.MatchString(id) {
				return "", fmt.Errorf("invalid protected ID in rule %d", i+1)
			}
			r.Exclude = append(r.Exclude, id)
		}
		rules[i] = r
	}
	b, err := json.Marshal(rules)
	return string(b), err
}

func (p *plugin) library(ctx context.Context, f url.Values) (view, error) {
	v := view{Revision: p.revision(), Live: p.config["mode"] == "DELETE"}
	source := p
	if f != nil {
		if f.Get("revision") != v.Revision {
			return view{}, fmt.Errorf("rules changed or session expired. Reload before editing")
		}
		raw, err := parseCards(f)
		if err != nil {
			return view{}, err
		}
		source = &plugin{native: p.native, config: maps.Clone(p.config)}
		source.config["rules"] = raw
		if _, err = source.rules(); err != nil {
			return view{}, err
		}
		switch f.Get("action") {
		case "preview":
			v.Draft = true
			source.config["mode"] = ""
		case "save":
			if v.Live && f.Get("apply") != "yes" {
				return view{}, fmt.Errorf("confirm applying rules to automatic deletion")
			}
			w := p.store
			if w == nil {
				host := sdk.Host()
				if host == nil {
					return view{}, fmt.Errorf("Silo configuration service unavailable")
				}
				w = host
			}
			if err = w.SetGlobalConfigEntry(ctx, "retention", map[string]any{"rules": raw, "mode": p.config["mode"]}); err != nil {
				return view{}, fmt.Errorf("Silo could not confirm the save. Reload to verify your settings")
			}
			p.config["rules"] = raw
			v.Revision = p.revision()
			v.Saved = true
		default:
			return view{}, fmt.Errorf("unknown rule action")
		}
	}
	rules, err := source.advancedRules()
	if err != nil {
		v.Warning = err.Error()
	}
	v.Rules = rules
	v.Limit, _ = p.native.limit()
	v.Native, err = p.native.rules()
	if err != nil {
		v.Warning += " " + err.Error()
	}
	v.Inventory = p.inventory(ctx)
	rows, err := p.scan(ctx)
	if err != nil {
		v.Warning += " Library unavailable. " + err.Error()
		return v, nil
	}
	v.Rows = rows
	v.Policy, _ = source.evaluate(rows, time.Now())
	return v, nil
}
