package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sync"
)

// SemanticDictionary mirrors semantic_dict.v1.json (R5 single-source semantic dictionary).
type SemanticDictionary struct {
	DictVersion string          `json:"dict_version"`
	ShortID     ShortIDSpec     `json:"short_id"`
	Actions     ActionDictSpec  `json:"actions"`
	Routes      RouteDictSpec   `json:"routes"`
	Locators    LocatorDictSpec `json:"locators"`
}

// ShortIDSpec defines deterministic short ID generation and attribute rules.
type ShortIDSpec struct {
	Attribute        string   `json:"attribute"`
	Prefix           string   `json:"prefix"`
	HexLength        int      `json:"hex_length"`
	LegacyAttributes []string `json:"legacy_attributes"`
}

// ActionDictSpec defines action matching priority and rules.
type ActionDictSpec struct {
	MatchPriority []string `json:"match_priority"`
	Rules         []any    `json:"rules"`
}

// RouteDictSpec defines route normalization and template extraction rules.
type RouteDictSpec struct {
	PreserveHash    bool                `json:"preserve_hash"`
	SensitiveParams []string            `json:"sensitive_params"`
	Templates       []RouteTemplateSpec `json:"templates"`
}

// RouteTemplateSpec maps a parameterized route template to a business object type.
type RouteTemplateSpec struct {
	RouteTemplate string `json:"route_template"`
	ObjectType    string `json:"object_type"`
	IDParam       string `json:"id_param"`
}

// LocatorDictSpec defines supported semantic locator types.
type LocatorDictSpec struct {
	Types []string `json:"types"`
}

var (
	semanticDictOnce sync.Once
	semanticDictData SemanticDictionary
	shortIDRegex     *regexp.Regexp
)

func loadSemanticDictionary() {
	semanticDictOnce.Do(func() {
		if err := json.Unmarshal(SemanticDictJSON, &semanticDictData); err != nil {
			panic(fmt.Sprintf("assets: failed to parse embedded semantic_dict.v1.json: %v", err))
		}
		pattern := fmt.Sprintf("^%s[a-f0-9]{%d}$",
			regexp.QuoteMeta(semanticDictData.ShortID.Prefix),
			semanticDictData.ShortID.HexLength,
		)
		shortIDRegex = regexp.MustCompile(pattern)
	})
}

// GetSemanticDictionary returns a defensive copy of the embedded R5 semantic dictionary.
func GetSemanticDictionary() SemanticDictionary {
	loadSemanticDictionary()
	d := semanticDictData
	d.ShortID.LegacyAttributes = slices.Clone(semanticDictData.ShortID.LegacyAttributes)
	d.Actions.MatchPriority = slices.Clone(semanticDictData.Actions.MatchPriority)
	d.Actions.Rules = slices.Clone(semanticDictData.Actions.Rules)
	d.Routes.SensitiveParams = slices.Clone(semanticDictData.Routes.SensitiveParams)
	d.Routes.Templates = slices.Clone(semanticDictData.Routes.Templates)
	d.Locators.Types = slices.Clone(semanticDictData.Locators.Types)
	return d
}

// DictVersion returns the embedded semantic dictionary version string.
func DictVersion() string {
	loadSemanticDictionary()
	return semanticDictData.DictVersion
}

// IsValidShortID checks whether id strictly matches <prefix><lowercase-hex{hex_length}>.
func IsValidShortID(id string) bool {
	loadSemanticDictionary()
	return shortIDRegex.MatchString(id)
}

// CreateShortID computes a deterministic short ID matching r5_shared/semantic_dict/index.mjs:
//
//	sha256(JSON.stringify([dict_version, identity, salt]))[:hex_length] prefixed with short_id.prefix
//
// HTML escaping is disabled so characters like '<', '>', and '&' serialize identically to JS JSON.stringify.
func CreateShortID(identity any, salt *string) (string, error) {
	loadSemanticDictionary()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode([]any{semanticDictData.DictVersion, identity, salt}); err != nil {
		return "", fmt.Errorf("assets: encode short id payload: %w", err)
	}
	payload := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	sum := sha256.Sum256(payload)
	hexDigest := hex.EncodeToString(sum[:])
	n := semanticDictData.ShortID.HexLength
	if n > len(hexDigest) {
		n = len(hexDigest)
	}
	return semanticDictData.ShortID.Prefix + hexDigest[:n], nil
}
