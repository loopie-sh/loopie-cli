package assets

import (
	"slices"
	"strings"
	"testing"
)

func strPtr(s string) *string {
	return &s
}

func TestSemanticDictionaryFields(t *testing.T) {
	if got := DictVersion(); got != "r5-dict-20261204-v1" {
		t.Fatalf("DictVersion() = %q, want %q", got, "r5-dict-20261204-v1")
	}

	d := GetSemanticDictionary()
	if d.DictVersion != "r5-dict-20261204-v1" {
		t.Errorf("DictVersion = %q, want %q", d.DictVersion, "r5-dict-20261204-v1")
	}

	if d.ShortID.Attribute != "data-loopie-id" {
		t.Errorf("ShortID.Attribute = %q, want %q", d.ShortID.Attribute, "data-loopie-id")
	}
	if d.ShortID.Prefix != "sl_" {
		t.Errorf("ShortID.Prefix = %q, want %q", d.ShortID.Prefix, "sl_")
	}
	if d.ShortID.HexLength != 12 {
		t.Errorf("ShortID.HexLength = %d, want 12", d.ShortID.HexLength)
	}
	wantLegacy := []string{"data-sl-id", "data-semantic-id", "data-track-id"}
	if !slices.Equal(d.ShortID.LegacyAttributes, wantLegacy) {
		t.Errorf("ShortID.LegacyAttributes = %v, want %v", d.ShortID.LegacyAttributes, wantLegacy)
	}

	wantPriority := []string{"loopie_id", "role_name", "route_chain", "stable_attr"}
	if !slices.Equal(d.Actions.MatchPriority, wantPriority) {
		t.Errorf("Actions.MatchPriority = %v, want %v", d.Actions.MatchPriority, wantPriority)
	}
	if len(d.Actions.Rules) != 0 {
		t.Errorf("len(Actions.Rules) = %d, want 0", len(d.Actions.Rules))
	}

	if !d.Routes.PreserveHash {
		t.Errorf("Routes.PreserveHash = false, want true")
	}
	wantSensitive := []string{"token", "access_token", "session", "sid", "email", "phone", "password", "code"}
	if !slices.Equal(d.Routes.SensitiveParams, wantSensitive) {
		t.Errorf("Routes.SensitiveParams = %v, want %v", d.Routes.SensitiveParams, wantSensitive)
	}
	wantTemplates := []RouteTemplateSpec{
		{RouteTemplate: "/article/:slug", ObjectType: "article", IDParam: "slug"},
	}
	if !slices.Equal(d.Routes.Templates, wantTemplates) {
		t.Errorf("Routes.Templates = %+v, want %+v", d.Routes.Templates, wantTemplates)
	}

	wantLocators := []string{"loopie_id", "role+name", "route+text"}
	if !slices.Equal(d.Locators.Types, wantLocators) {
		t.Errorf("Locators.Types = %v, want %v", d.Locators.Types, wantLocators)
	}
}

func TestGetSemanticDictionaryReadOnlyCopy(t *testing.T) {
	first := GetSemanticDictionary()
	first.ShortID.LegacyAttributes[0] = "mutated"
	first.Routes.SensitiveParams[0] = "mutated"
	first.Routes.Templates[0].ObjectType = "mutated"

	second := GetSemanticDictionary()
	if second.ShortID.LegacyAttributes[0] != "data-sl-id" {
		t.Fatalf("LegacyAttributes mutated through copy: %v", second.ShortID.LegacyAttributes)
	}
	if second.Routes.SensitiveParams[0] != "token" {
		t.Fatalf("SensitiveParams mutated through copy: %v", second.Routes.SensitiveParams)
	}
	if second.Routes.Templates[0].ObjectType != "article" {
		t.Fatalf("Templates mutated through copy: %+v", second.Routes.Templates)
	}
}

func TestIsValidShortID(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"sl_09ce51e21ea0", true},
		{"sl_abcdef012345", true},
		{"sl_09CE51E21EA0", false},  // uppercase hex rejected
		{"id_09ce51e21ea0", false},  // wrong prefix
		{"sl_09ce51e21ea", false},   // 11 hex chars
		{"sl_09ce51e21ea00", false}, // 13 hex chars
		{"sl_09ce51e21eag", false},  // non-hex char
		{"", false},
	}

	for _, tc := range cases {
		if got := IsValidShortID(tc.id); got != tc.want {
			t.Errorf("IsValidShortID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestCreateShortIDMatchesNodeReference(t *testing.T) {
	// Reference vectors generated directly via Node.js from r5_shared/semantic_dict/index.mjs.
	vectors := []struct {
		name     string
		identity any
		salt     *string
		want     string
	}{
		{
			name:     "plain_nil",
			identity: "checkout_submit",
			salt:     nil,
			want:     "sl_09ce51e21ea0",
		},
		{
			name:     "plain_salt",
			identity: "checkout_submit",
			salt:     strPtr("btn1"),
			want:     "sl_9a566502787d",
		},
		{
			name:     "html_chars_nil",
			identity: "a&b<c>d",
			salt:     nil,
			want:     "sl_af25daf847a9",
		},
		{
			name:     "html_chars_salt",
			identity: "price < 100 & active > 0",
			salt:     strPtr("btn1"),
			want:     "sl_2197f382e96a",
		},
		{
			name:     "html_chars_in_salt",
			identity: "submit",
			salt:     strPtr("a&b<c>d"),
			want:     "sl_68400a5b231f",
		},
		{
			name:     "unicode_nil",
			identity: "Café button",
			salt:     nil,
			want:     "sl_dc99b14e3d5c",
		},
		{
			name:     "unicode_salt",
			identity: "Café button",
			salt:     strPtr("btn1"),
			want:     "sl_9380cc189526",
		},
		{
			name:     "empty_identity_nil",
			identity: "",
			salt:     nil,
			want:     "sl_2134bc895f7f",
		},
		{
			name:     "empty_identity_empty_salt",
			identity: "",
			salt:     strPtr(""),
			want:     "sl_3ae5d6061b91",
		},
		{
			name:     "array_identity",
			identity: []string{"button", "Submit & Pay <now>"},
			salt:     strPtr("btn1"),
			want:     "sl_c8420594a28d",
		},
		{
			name:     "object_identity",
			identity: map[string]string{"name": "Submit & Pay", "role": "button"},
			salt:     nil,
			want:     "sl_d7683da7e6df",
		},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CreateShortID(tc.identity, tc.salt)
			if err != nil {
				t.Fatalf("CreateShortID(%v, %v) unexpected error: %v", tc.identity, tc.salt, err)
			}
			if got != tc.want {
				t.Errorf("CreateShortID(%v, %v) = %q, want %q", tc.identity, tc.salt, got, tc.want)
			}
			if !IsValidShortID(got) {
				t.Errorf("IsValidShortID(%q) = false, want true", got)
			}
		})
	}
}

func TestL2PluginFSEmbedded(t *testing.T) {
	required := []string{
		"l2/dict.mjs",
		"l2/plan.mjs",
		"l2/static-evidence.mjs",
		"l2/webpack-loader.cjs",
		"l2/webpack-plugin.mjs",
		"l2/README.md",
	}
	for _, name := range required {
		data, err := L2PluginFS.ReadFile(name)
		if err != nil {
			t.Fatalf("L2PluginFS.ReadFile(%q) failed: %v", name, err)
		}
		if len(data) == 0 {
			t.Errorf("L2PluginFS file %q is empty", name)
		}
		if strings.Contains(string(data), "r5_shared") {
			t.Errorf("L2PluginFS file %q still contains broken r5_shared reference", name)
		}
	}
}
