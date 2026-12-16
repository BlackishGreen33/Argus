package store

import (
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"unicode/utf16"
)

var ErrInvalidMutation = errors.New("invalid mutation")

var triageStatuses = []string{"PENDING", "CONFIRMED", "DEFERRED", "FALSE_POSITIVE"}
var severities = []string{"CRITICAL", "HIGH", "MEDIUM", "LOW"}

type fieldRule struct {
	name     string
	min      int
	max      int
	nullable bool
}

var cveFieldRules = []fieldRule{
	{name: "title", min: 1, max: 512},
	{name: "description", min: 1, max: 20000},
	{name: "severity"},
	{name: "cvssScoreV2", nullable: true},
	{name: "cvssScoreV3", nullable: true},
	{name: "cvssScoreV4", nullable: true},
	{name: "affectedVersions"},
	{name: "cweIds"},
}

var componentFieldRules = []fieldRule{
	{name: "purl", min: 3, max: 512},
	{name: "cpe", max: 255, nullable: true},
	{name: "type", max: 255, nullable: true},
	{name: "vendor", max: 255, nullable: true},
	{name: "name", min: 1, max: 255},
	{name: "version", min: 1, max: 255},
	{name: "license", max: 1000, nullable: true},
	{name: "description", max: 20000, nullable: true},
	{name: "repository", nullable: true},
	{name: "publishDate", nullable: true},
	{name: "language", max: 255, nullable: true},
	{name: "recordTime", nullable: true},
}

// FieldRules selects the supported fields for one edit and reports invalid input.
type FieldRules struct {
	fields []fieldRule
}

func CVEFields() FieldRules { return FieldRules{fields: cveFieldRules} }

func ComponentCreateFields() FieldRules { return FieldRules{fields: componentFieldRules} }

func ComponentPatchFields() FieldRules { return FieldRules{fields: componentFieldRules[1:]} }

func ValidSeverity(value string) bool { return slices.Contains(severities, value) }

func ValidTriageStatus(value string) bool { return slices.Contains(triageStatuses, value) }

func ValidCandidateStatus(value string) bool { return value == "CONFIRMED" || value == "REJECTED" }

func (rules FieldRules) Select(input map[string]json.RawMessage) map[string]json.RawMessage {
	fields := make(map[string]json.RawMessage, len(rules.fields))
	for _, rule := range rules.fields {
		if raw, found := input[rule.name]; found {
			fields[rule.name] = raw
		}
	}
	return fields
}

func (rules FieldRules) Errors(input map[string]json.RawMessage, required ...string) map[string][]string {
	fieldErrors := map[string][]string{}
	for _, rule := range rules.fields {
		raw, found := input[rule.name]
		if !found {
			if slices.Contains(required, rule.name) {
				fieldErrors[rule.name] = []string{"Required"}
			}
			continue
		}
		if _, err := rule.decode(raw); err != nil {
			fieldErrors[rule.name] = []string{"Invalid value"}
		}
	}
	return fieldErrors
}

func (rules FieldRules) decodeEdits(raw map[string]json.RawMessage) (map[string]any, []string, error) {
	if raw == nil {
		return nil, nil, ErrInvalidMutation
	}
	edits := make(map[string]any, len(raw))
	names := make([]string, 0, len(raw))
	for _, rule := range rules.fields {
		input, exists := raw[rule.name]
		if !exists {
			continue
		}
		value, err := rule.decode(input)
		if err != nil {
			return nil, nil, err
		}
		edits[rule.name] = value
		names = append(names, rule.name)
	}
	if len(edits) != len(raw) {
		return nil, nil, ErrInvalidMutation
	}
	return edits, names, nil
}

func (rule fieldRule) decode(raw json.RawMessage) (any, error) {
	switch rule.name {
	case "cvssScoreV2", "cvssScoreV3", "cvssScoreV4":
		var score *float64
		if json.Unmarshal(raw, &score) != nil || (score != nil && (*score < 0 || *score > 10)) {
			return nil, ErrInvalidMutation
		}
		return score, nil
	case "affectedVersions", "cweIds":
		var entries []*string
		if json.Unmarshal(raw, &entries) != nil || entries == nil {
			return nil, ErrInvalidMutation
		}
		values := make([]string, len(entries))
		for i, entry := range entries {
			if entry == nil {
				return nil, ErrInvalidMutation
			}
			values[i] = *entry
		}
		return values, nil
	default:
		var value *string
		if json.Unmarshal(raw, &value) != nil || (value == nil && !rule.nullable) {
			return nil, ErrInvalidMutation
		}
		if value != nil {
			if rule.max > 0 {
				length := 0
				for _, char := range *value {
					length += utf16.RuneLen(char)
				}
				if length < rule.min || length > rule.max {
					return nil, ErrInvalidMutation
				}
			}
			if rule.name == "severity" && !ValidSeverity(*value) {
				return nil, ErrInvalidMutation
			}
			if rule.name == "repository" && *value != "" {
				parsed, err := url.Parse(*value)
				if err != nil || !parsed.IsAbs() {
					return nil, ErrInvalidMutation
				}
			}
		}
		return value, nil
	}
}
