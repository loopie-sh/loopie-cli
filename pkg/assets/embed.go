package assets

import (
	"embed"
)

//go:embed taxonomy.json
var TaxonomyJSON []byte

//go:embed actions.json
var ActionsJSON []byte

//go:embed semantic_dict.v1.json
var SemanticDictJSON []byte

//go:embed l2/*
var L2PluginFS embed.FS

//go:embed all:skill-template
var SkillTemplateFS embed.FS

//go:embed manual/index.html
var ManualHTML []byte

//go:embed manual/dashboard.* manual/vendor/*
var DashboardFS embed.FS

//go:embed manual/locales/*.json
var LocalesFS embed.FS

// GetLocale returns raw JSON bytes for a specific language
func GetLocale(lang string) ([]byte, error) {
	return LocalesFS.ReadFile("manual/locales/" + lang + ".json")
}
