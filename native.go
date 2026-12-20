package main

import (
	"fmt"
	"strings"
)

// Silo stores these fields separately from the advanced editor's retention entry.
type nativeSettings map[string]any

func (s nativeSettings) number(key string, fallback, maximum int) (int, error) {
	value, ok := s[key]
	if !ok {
		return fallback, nil
	}
	n, ok := value.(float64)
	if !ok || n < 1 || n > float64(maximum) || float64(int(n)) != n {
		return 0, fmt.Errorf("cleanup disabled: %s must be an integer from 1 to %d", key, maximum)
	}
	return int(n), nil
}

func (s nativeSettings) limit() (int, error) { return s.number("limit", 5, 5) }

func (s nativeSettings) rules() ([]rule, error) {
	var result []rule
	if _, err := s.limit(); err != nil {
		return nil, err
	}
	for _, kind := range []string{"movie", "series"} {
		if s[kind+"_enabled"] != true {
			continue
		}
		fallback := 90
		if kind == "series" {
			fallback = 180
		}
		days, err := s.number(kind+"_days", fallback, 36500)
		if err != nil {
			return nil, err
		}
		activity := "never"
		if value, ok := s[kind+"_activity"]; ok {
			activity, _ = value.(string)
			if activity != "any" && activity != "never" && activity != "played" {
				return nil, fmt.Errorf("cleanup disabled: invalid %s playback filter", kind)
			}
		}
		r := rule{Kind: kind, Activity: activity, Days: days}
		if value, ok := s[kind+"_exclude"]; ok {
			text, valid := value.(string)
			if !valid {
				return nil, fmt.Errorf("cleanup disabled: invalid %s exclusions", kind)
			}
			for _, id := range strings.Fields(strings.ReplaceAll(text, ",", " ")) {
				if !externalID.MatchString(id) {
					return nil, fmt.Errorf("cleanup disabled: invalid %s ID %q", kind, id)
				}
				r.Exclude = append(r.Exclude, id)
			}
		}
		result = append(result, r)
	}
	return result, nil
}

func (p *plugin) rules() ([]rule, error) {
	advanced, err := p.advancedRules()
	if err != nil {
		return nil, err
	}
	native, err := p.native.rules()
	if err != nil {
		return nil, err
	}
	for i := range native {
		native[i].native = true
	}
	return append(advanced, native...), nil
}
