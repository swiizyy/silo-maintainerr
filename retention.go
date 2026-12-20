package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	pb "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

type timeline struct {
	added, last     time.Time
	played, unknown bool
}

func record(events map[string]timeline, id string, at time.Time, play bool) {
	if id == "" {
		return
	}
	a := events[id]
	a.unknown = a.unknown || at.IsZero()
	if play {
		a.played = true
		if at.After(a.last) {
			a.last = at
		}
	} else if at.After(a.added) {
		a.added = at
	}
	events[id] = a
}

type rule struct {
	native   bool
	Kind     string   `json:"kind"`
	Days     int      `json:"days"`
	Activity string   `json:"activity"`
	Title    string   `json:"title"`
	Exclude  []string `json:"exclude_ids"`
}

func (p *plugin) advancedRules() ([]rule, error) {
	raw := p.config["rules"]
	if raw == "" {
		return nil, nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	var rules []rule
	if d.Decode(&rules) != nil || rules == nil || d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("cleanup disabled: expected a JSON array of rules with supported fields")
	}
	for i, r := range rules {
		if (r.Kind != "movie" && r.Kind != "series") || r.Days < 1 || r.Days > 36500 || (r.Activity != "any" && r.Activity != "never" && r.Activity != "played") {
			return nil, fmt.Errorf("cleanup disabled: check kind, days and activity in rule %d", i+1)
		}
	}
	return rules, nil
}

func (p *plugin) evaluate(rows []row, now time.Time) (string, error) {
	rules, err := p.rules()
	if err != nil {
		return "", err
	}
	keep, err := p.protections()
	if err != nil {
		return "", err
	}
	count := 0
	for i := range rows {
		r := &rows[i]
		r.Reason = ""
		_, r.Protected = keep[r.Kind+":"+r.External]
		if r.Protected {
			continue
		}
		if r.Unknown || r.Added.IsZero() || r.Target.Path == "" {
			continue
		}
		since := r.Added
		if r.Last.After(since) {
			since = r.Last
		}

		for n, f := range rules {
			if f.Kind != r.Kind {
				continue
			}
			if r.Reason != "" || !strings.Contains(strings.ToLower(r.Title), strings.ToLower(f.Title)) {
				continue
			}
			if f.Activity == "played" && !r.Played || f.Activity == "never" && r.Played {
				continue
			}
			if now.Sub(since) >= time.Duration(f.Days)*24*time.Hour {
				label := fmt.Sprintf("Advanced rule %d", n+1)
				if f.native {
					label = "Silo · " + f.Kind
				}
				r.Reason = fmt.Sprintf("%s · %d days inactive · since %s UTC", label, f.Days, since.UTC().Format("2006-01-02"))
			}
		}
		if r.Reason != "" {
			count++
		}
	}
	if len(rules) == 0 {
		return "Automatic cleanup is off. Add a rule above to get started.", nil
	}
	mode := "Preview only"
	if p.config["mode"] == "DELETE" {
		limit, _ := p.native.limit()
		mode = fmt.Sprintf("Automatic deletion enabled (up to %d per run)", limit)
	}
	return fmt.Sprintf("%s · %d matches", mode, count), nil
}

func (p *plugin) remove(ctx context.Context, r row) error {
	keep, err := p.protections()
	if err != nil {
		return err
	}
	if _, ok := keep[r.Kind+":"+r.External]; ok {
		return fmt.Errorf("protected title: remove its protection first")
	}
	path := fmt.Sprintf("/api/v3/%s/%d", r.Kind, r.Target.ID)
	var current target
	if err := p.call(ctx, r.App, "GET", path, &current); err != nil {
		return err
	}
	if current != r.Target {
		return fmt.Errorf("Arr record changed, refresh before removal")
	}
	return p.call(ctx, r.App, "DELETE", path+"?deleteFiles=true", nil)
}

func (p *plugin) Run(ctx context.Context, q *pb.RunScheduledTaskRequest) (*pb.RunScheduledTaskResponse, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if q.TaskKey != "retention" && !strings.HasSuffix(q.TaskKey, ":retention") {
		return nil, fmt.Errorf("unexpected task")
	}
	rules, err := p.rules()
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return &pb.RunScheduledTaskResponse{}, nil
	}
	rows, err := p.scan(ctx)
	if err != nil {
		return nil, err
	}
	summary, err := p.evaluate(rows, time.Now())
	if err != nil {
		return nil, err
	}
	limit, _ := p.native.limit()
	var titles []any
	for _, r := range rows {
		if r.Reason == "" {
			continue
		}
		if len(titles) >= limit {
			break
		}
		if p.config["mode"] == "DELETE" {
			// Recheck Silo activity and the identity of each queued title.
			fresh, err := p.scan(ctx)
			if err != nil {
				return nil, err
			}
			if _, err = p.evaluate(fresh, time.Now()); err != nil {
				return nil, err
			}
			valid := false
			for _, candidate := range fresh {
				if candidate.Token == r.Token && candidate.Reason != "" {
					valid = true
					break
				}
			}
			if !valid {
				continue
			}
			if err = p.remove(ctx, r); err != nil {
				return nil, fmt.Errorf("after %d removals, %s: %w", len(titles), r.Title, err)
			}
		}
		titles = append(titles, r.Title)
	}
	out, err := structpb.NewStruct(map[string]any{"summary": summary, "titles": titles})
	return &pb.RunScheduledTaskResponse{Output: out}, err
}
