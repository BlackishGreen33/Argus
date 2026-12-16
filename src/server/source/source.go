package source

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

//go:embed comp.sql
var componentSQL string

//go:embed vul.sql
var cveSQL string

type Component struct {
	PURL        string  `json:"purl"`
	CPE         *string `json:"cpe"`
	Type        *string `json:"type"`
	Vendor      *string `json:"vendor"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	License     *string `json:"license"`
	Description *string `json:"description"`
	Repository  *string `json:"repository"`
	PublishDate *string `json:"publishDate"`
	Language    *string `json:"language"`
	RecordTime  *string `json:"recordTime"`
}

type CVE struct {
	SourceID          string   `json:"sourceId"`
	SourceName        *string  `json:"sourceName"`
	SourcePublishDate *string  `json:"sourcePublishDate"`
	SourceUpdateDate  *string  `json:"sourceUpdateDate"`
	SourceLink        *string  `json:"sourceLink"`
	AffectedVersion   *string  `json:"affectedVersion"`
	CVSSScoreV4       *float64 `json:"cvssScoreV4"`
	CVSSScoreV3       *float64 `json:"cvssScoreV3"`
	CVSSScoreV2       *float64 `json:"cvssScoreV2"`
	Severity          *string  `json:"severity"`
	Type              *string  `json:"type"`
	CWEID             *string  `json:"cweId"`
	Description       *string  `json:"description"`
	CVEID             string   `json:"cveId"`
	Title             *string  `json:"title"`
}

type Data struct {
	Components []Component `json:"components"`
	CVEs       []CVE       `json:"cves"`
	Checksum   string      `json:"checksum"`
}

func Load() (Data, error) {
	components, err := parseComponents(componentSQL)
	if err != nil {
		return Data{}, fmt.Errorf("comp.sql: %w", err)
	}

	cves, err := parseCVEs(cveSQL)
	if err != nil {
		return Data{}, fmt.Errorf("vul.sql: %w", err)
	}

	checksum := sha256.New()
	checksum.Write([]byte(componentSQL))
	checksum.Write([]byte(cveSQL))
	return Data{Components: components, CVEs: cves, Checksum: hex.EncodeToString(checksum.Sum(nil))}, nil
}

func Match(cve CVE, components []Component) []Component {
	sourceCPEs := Array(cve.AffectedVersion)
	for i, item := range sourceCPEs {
		sourceCPEs[i] = strings.ToLower(item)
	}
	var matches []Component
	for _, component := range components {
		cpe := strings.ToLower(text(component.CPE))
		if cpe == "" {
			continue
		}
		for _, sourceCPE := range sourceCPEs {
			if strings.HasPrefix(sourceCPE, cpe) || strings.HasPrefix(cpe, sourceCPE) {
				matches = append(matches, component)
				break
			}
		}
	}
	return matches
}

func Array(value *string) []string {
	if value == nil || *value == "" {
		return []string{}
	}
	var items []any
	if err := json.Unmarshal([]byte(*value), &items); err == nil && items != nil {
		return stringsFromJSON(items)
	}
	return []string{*value}
}

func ArrayJSON(raw []byte) []string {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err == nil {
		switch value := decoded.(type) {
		case []any:
			return stringsFromJSON(value)
		case string:
			return Array(&value)
		}
	}
	return []string{}
}

func stringsFromJSON(items []any) []string {
	strings := make([]string, len(items))
	for i, item := range items {
		strings[i] = stringFromJSON(item)
	}
	return strings
}

func stringFromJSON(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case float64:
		normalized, _ := json.Marshal(value)
		return string(normalized)
	case []any:
		items := stringsFromJSON(value)
		for i, item := range value {
			if item == nil {
				items[i] = ""
			}
		}
		return strings.Join(items, ",")
	default:
		return "[object Object]"
	}
}

func parseComponents(sql string) ([]Component, error) {
	rows, err := readInsertRows(sql, 12)
	if err != nil {
		return nil, err
	}
	result := make([]Component, 0, len(rows))
	for i, row := range rows {
		if row[0] == nil {
			return nil, fmt.Errorf("row %d is missing a PURL", i+1)
		}
		result = append(result, Component{
			PURL: *row[0], CPE: row[1], Type: row[2], Vendor: row[3],
			Name: text(row[4]), Version: text(row[5]), License: row[6],
			Description: row[7], Repository: row[8], PublishDate: row[9],
			Language: row[10], RecordTime: row[11],
		})
	}
	return result, nil
}

func parseCVEs(sql string) ([]CVE, error) {
	rows, err := readInsertRows(sql, 15)
	if err != nil {
		return nil, err
	}
	result := make([]CVE, 0, len(rows))
	for i, row := range rows {
		if row[0] == nil || row[13] == nil {
			return nil, fmt.Errorf("row %d is missing a CVE or source identifier", i+1)
		}
		result = append(result, CVE{
			SourceID: *row[0], SourceName: row[1], SourcePublishDate: row[2],
			SourceUpdateDate: row[3], SourceLink: row[4], AffectedVersion: row[5],
			CVSSScoreV4: score(row[6]), CVSSScoreV3: score(row[7]), CVSSScoreV2: score(row[8]),
			Severity: row[9], Type: row[10], CWEID: row[11], Description: row[12],
			CVEID: *row[13], Title: row[14],
		})
	}
	return result, nil
}

var insertPattern = regexp.MustCompile(`(?is)\bINSERT\s+INTO\b.*?\bVALUES\s*\(`)

func readInsertRows(sql string, columns int) ([][]*string, error) {
	var rows [][]*string
	for {
		match := insertPattern.FindStringIndex(sql)
		if match == nil {
			return rows, nil
		}
		sql = sql[match[1]-1:]
		for {
			row, rest, err := readTuple(sql)
			if err != nil {
				return nil, fmt.Errorf("row %d: %w", len(rows)+1, err)
			}
			if len(row) != columns {
				return nil, fmt.Errorf("row %d has %d columns, expected %d", len(rows)+1, len(row), columns)
			}
			rows = append(rows, row)
			sql = strings.TrimLeftFunc(rest, unicode.IsSpace)
			if !strings.HasPrefix(sql, ",") {
				break
			}
			sql = strings.TrimLeftFunc(sql[1:], unicode.IsSpace)
			if !strings.HasPrefix(sql, "(") {
				return nil, fmt.Errorf("row %d: expected a VALUES tuple", len(rows)+1)
			}
		}
	}
}

func readTuple(sql string) ([]*string, string, error) {
	var values []*string
	var current strings.Builder
	quoted := false
	depth := 1
	for i := 1; i < len(sql); i++ {
		ch := sql[i]
		switch {
		case quoted && i+1 < len(sql) && ch == '\\':
			current.WriteString(sql[i : i+2])
			i++
		case quoted && i+1 < len(sql) && ch == '\'' && sql[i+1] == '\'':
			current.WriteByte(ch)
			i++
		case ch == '\'':
			quoted = !quoted
		case !quoted && ch == ',' && depth == 1:
			values = append(values, normalize(current.String()))
			current.Reset()
		default:
			if !quoted && ch == '(' {
				depth++
			}
			if !quoted && ch == ')' {
				depth--
				if depth == 0 {
					return append(values, normalize(current.String())), sql[i+1:], nil
				}
			}
			current.WriteByte(ch)
		}
	}
	return nil, "", fmt.Errorf("unterminated VALUES tuple")
}

func normalize(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "NULL") {
		return nil
	}
	for _, pair := range [][2]string{
		{`\'`, "'"}, {`\\`, `\`}, {`\n`, "\n"}, {`\r`, "\r"}, {`\t`, "\t"},
	} {
		value = strings.ReplaceAll(value, pair[0], pair[1])
	}
	return &value
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func score(value *string) *float64 {
	score, err := strconv.ParseFloat(text(value), 64)
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) {
		return nil
	}
	return &score
}
