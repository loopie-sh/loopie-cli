package taxonomy

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/loopie/cli/pkg/assets"
)

type TagItem struct {
	TagID        string `json:"tag_id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	CategoryName string `json:"category_name,omitempty"`
}

type SubgenreDef struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	NameZh        string                 `json:"name_zh,omitempty"`
	GenreID       string                 `json:"genre_id,omitempty"`
	GenreName     string                 `json:"genre_name,omitempty"`
	GenreType     string                 `json:"genre_type,omitempty"`
	TagCategories map[string]interface{} `json:"tag_categories,omitempty"`
}

type GenreDef struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	NameZh    string        `json:"name_zh,omitempty"`
	Type      string        `json:"type"`
	Subgenres []SubgenreDef `json:"subgenres"`
}

type TaxonomyFile struct {
	Genres []GenreDef `json:"genres"`
}

type TaxonomyResult struct {
	IsValid       bool          `json:"is_valid"`
	Genre         *GenreInfo    `json:"genre"`
	Subgenre      *SubgenreInfo `json:"subgenre"`
	FeatureTags   []TagItem     `json:"feature_tags"`
	FeatureTagIDs []string      `json:"feature_tag_ids"`
}

type GenreInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameZh string `json:"name_zh,omitempty"`
	Type   string `json:"type"`
}

type SubgenreInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameZh string `json:"name_zh,omitempty"`
}

type IndexCache struct {
	GenresMap       map[string]GenreDef
	SubgenresMap    map[string]SubgenreDef
	TagsMap         map[string]TagItem
	SubgenreTagsMap map[string]map[string]bool
}

var (
	cacheOnce  sync.Once
	indexCache *IndexCache
)

var CategoryDisplayNames = map[string]string{
	"core_features":      "Core Features",
	"monetization":       "Monetization",
	"social_engagement":  "Social & Growth",
	"technical_platform": "Technical Platform",
	"content_theme":      "Content & Compliance",
}

func BuildIndex() *IndexCache {
	cacheOnce.Do(func() {
		var f TaxonomyFile
		_ = json.Unmarshal(assets.TaxonomyJSON, &f)

		genresMap := make(map[string]GenreDef)
		subgenresMap := make(map[string]SubgenreDef)
		tagsMap := make(map[string]TagItem)
		subgenreTagsMap := make(map[string]map[string]bool)

		for _, g := range f.Genres {
			if g.Type == "" {
				g.Type = "App"
			}
			genresMap[g.ID] = g

			for _, sg := range g.Subgenres {
				sg.GenreID = g.ID
				sg.GenreName = g.Name
				sg.GenreType = g.Type
				subgenresMap[sg.ID] = sg

				sTags := make(map[string]bool)
				if sg.TagCategories != nil {
					for catKey, tagListRaw := range sg.TagCategories {
						if list, ok := tagListRaw.([]interface{}); ok {
							for _, tRaw := range list {
								tagID := ""
								tagName := ""
								if s, ok := tRaw.(string); ok {
									tagID = s
									tagName = strings.ReplaceAll(s, "_", " ")
								} else if m, ok := tRaw.(map[string]interface{}); ok {
									if id, ok := m["tag_id"].(string); ok {
										tagID = id
									}
									if name, ok := m["name"].(string); ok {
										tagName = name
									} else {
										tagName = tagID
									}
								}
								if tagID != "" {
									sTags[tagID] = true
									tagsMap[tagID] = TagItem{
										TagID:        tagID,
										Name:         tagName,
										Category:     catKey,
										CategoryName: CategoryDisplayNames[catKey],
									}
								}
							}
						}
					}
				}
				subgenreTagsMap[sg.ID] = sTags
			}
		}

		indexCache = &IndexCache{
			GenresMap:       genresMap,
			SubgenresMap:    subgenresMap,
			TagsMap:         tagsMap,
			SubgenreTagsMap: subgenreTagsMap,
		}
	})
	return indexCache
}

type ValidationResult struct {
	Valid       bool
	Errors      []string
	ValidTagIDs []string
}

func ValidateTaxonomy(genreId, subgenreId string, tagIds []string) ValidationResult {
	idx := BuildIndex()
	var errs []string

	if genreId == "" || idx.GenresMap[genreId].ID == "" {
		var available []string
		for k := range idx.GenresMap {
			available = append(available, k)
		}
		errs = append(errs, fmt.Sprintf("Invalid genre_id: '%s'. Expected one of: %s", genreId, strings.Join(available, ", ")))
	}

	validSubgenre := false
	if subgenreId == "" || idx.SubgenresMap[subgenreId].ID == "" {
		errs = append(errs, fmt.Sprintf("Invalid subgenre_id: '%s'", subgenreId))
	} else {
		sg := idx.SubgenresMap[subgenreId]
		if genreId != "" && sg.GenreID != genreId {
			errs = append(errs, fmt.Sprintf("Subgenre '%s' does not belong to Genre '%s'. Belongs to '%s'", subgenreId, genreId, sg.GenreID))
		} else {
			validSubgenre = true
		}
	}

	var validTagIds []string
	allowedTags := make(map[string]bool)
	if validSubgenre {
		allowedTags = idx.SubgenreTagsMap[subgenreId]
	}

	for _, tid := range tagIds {
		if allowedTags != nil && allowedTags[tid] {
			validTagIds = append(validTagIds, tid)
		} else {
			errs = append(errs, fmt.Sprintf("Tag '%s' does not exist in subgenre '%s'", tid, subgenreId))
		}
	}

	return ValidationResult{
		Valid:       len(errs) == 0,
		Errors:      errs,
		ValidTagIDs: validTagIds,
	}
}

type GenreRule struct {
	GenreID         string
	DefaultSubgenre string
	Test            func(text string, deps []string) (bool, string, int)
}

var (
	compiledRegexMu sync.RWMutex
	compiledRegex   = make(map[string]*regexp.Regexp)
)

func regexMatch(pattern, text string) bool {
	compiledRegexMu.RLock()
	re, ok := compiledRegex[pattern]
	compiledRegexMu.RUnlock()
	if !ok {
		compiled, err := regexp.Compile(`(?i)` + pattern)
		if err != nil {
			return false
		}
		compiledRegexMu.Lock()
		compiledRegex[pattern] = compiled
		compiledRegexMu.Unlock()
		re = compiled
	}
	return re.MatchString(text)
}

func hasAnyDep(deps []string, needles ...string) bool {
	for _, dep := range deps {
		for _, needle := range needles {
			if strings.Contains(dep, needle) {
				return true
			}
		}
	}
	return false
}

var GenreRules = []GenreRule{
	{
		GenreID:         "game_strategy",
		DefaultSubgenre: "4x_march_battle_slg",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(civilization|4x|slg|turn-based strategy|tbs|empire builder|hex grid|tactical strategy)\b`, text) {
				return true, "4x_march_battle_slg", 95
			}
			if regexMatch(`\b(tower defense|tower-defense|td game|hero placement)\b`, text) {
				return true, "tower_defense_tactical", 95
			}
			if regexMatch(`\b(auto chess|autochess|auto-battler|squad battler)\b`, text) {
				return true, "auto_chess_battler", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_rpg",
		DefaultSubgenre: "anime_gacha_open_world",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(gacha|anime rpg|open-world rpg)\b`, text) {
				return true, "anime_gacha_open_world", 95
			}
			if regexMatch(`\b(idle rpg|afk rpg|hero collector)\b`, text) {
				return true, "idle_afk_hero_collector", 95
			}
			if regexMatch(`\b(mmorpg|mmo rpg|guild battle|guild raid|multiplayer rpg)\b`, text) {
				return true, "mmorpg_guild_sandbox", 90
			}
			if regexMatch(`\b(hack and slash|arpg|action rpg|dungeon crawler|roguelike)\b`, text) {
				return true, "arpg_hack_and_slash", 85
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_action_shooter",
		DefaultSubgenre: "battle_royale_survival",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(battle royale|tactical survival)\b`, text) {
				return true, "battle_royale_survival", 95
			}
			if regexMatch(`\b(fps|tps|first-person shooter|third-person shooter|shooter game)\b`, text) {
				return true, "battle_royale_survival", 90
			}
			if regexMatch(`\b(moba|5v5|competitive esports)\b`, text) {
				return true, "moba_competitive_esports", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_casual_puzzle",
		DefaultSubgenre: "match_3_meta_renovation",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(match-3|match 3|match three|tile match)\b`, text) {
				return true, "match_3_meta_renovation", 95
			}
			if regexMatch(`\b(puzzle game|sliding puzzle|jigsaw|word puzzle|sudoku|crossword)\b`, text) {
				return true, "merge_mechanic_puzzle", 90
			}
			if hasAnyDep(deps, "phaser", "kaboom", "boardgame.io") && regexMatch(`\b(puzzle|board|tile)\b`, text) {
				return true, "merge_mechanic_puzzle", 80
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_simulation",
		DefaultSubgenre: "farming_village_builder",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(farming|village builder|town builder|city builder|simulation tycoon|tycoon game)\b`, text) {
				return true, "farming_village_builder", 95
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_casino_card",
		DefaultSubgenre: "social_slots_progressive",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(slots|casino|poker|baccarat|roulette|card game|deckbuilder)\b`, text) {
				return true, "social_slots_progressive", 95
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "game_hybrid_casual",
		DefaultSubgenre: "io_crowd_survival_roguelike",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(endless runner|crowd survival|arcade game|pinball|racing game)\b`, text) {
				return true, "io_crowd_survival_roguelike", 90
			}
			if hasAnyDep(deps, "phaser", "pixi.js", "kaboom", "matter-js") {
				return true, "io_crowd_survival_roguelike", 75
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "finance_fintech",
		DefaultSubgenre: "personal_budgeting_accounting",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(budget|expense|accounting|ledger|bookkeeping|personal finance|currency converter)\b`, text) ||
				hasAnyDep(deps, "dinero.js", "currency.js") {
				return true, "personal_budgeting_accounting", 95
			}
			if regexMatch(`\b(crypto|web3|wallet|defi|ethereum|bitcoin|dex|blockchain)\b`, text) ||
				hasAnyDep(deps, "ethers", "web3", "wagmi", "viem") {
				return true, "crypto_wallet_exchange", 95
			}
			if regexMatch(`\b(stock trading|wealth management|investment portfolio|stock market)\b`, text) ||
				hasAnyDep(deps, "lightweight-charts", "ccxt") {
				return true, "stock_trading_investment", 90
			}
			if regexMatch(`\b(mobile wallet|qr payment|payment gateway|billing portal)\b`, text) {
				return true, "mobile_wallet_qr_payment", 85
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "photo_and_video",
		DefaultSubgenre: "short_video_creation_editor",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(photo manager|photo album|photo gallery|image editor|video editor|video maker|short video|timeline editor)\b`, text) ||
				hasAnyDep(deps, "@ffmpeg/", "ffmpeg", "cropperjs", "fabric", "konva") {
				return true, "short_video_creation_editor", 95
			}
			if regexMatch(`\b(beauty camera|selfie|portrait retouch)\b`, text) {
				return true, "portrait_beauty_selfie_camera", 95
			}
			if regexMatch(`\b(raw grading|color grading|photo retouch)\b`, text) {
				return true, "pro_photo_editor_raw_grading", 90
			}
			if regexMatch(`\b(generative ai|ai art|ai avatar|avatar generator|image generation)\b`, text) {
				return true, "ai_generative_art_avatar", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "entertainment",
		DefaultSubgenre: "ott_svod_streaming",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(media player|media library|ott|svod|video streaming|movie catalog|tv show)\b`, text) ||
				hasAnyDep(deps, "hls.js", "video.js", "dashjs", "wavesurfer.js") {
				return true, "ott_svod_streaming", 95
			}
			if regexMatch(`\b(live streaming|ugc broadcast|live broadcast)\b`, text) {
				return true, "live_streaming_ugc", 95
			}
			if regexMatch(`\b(manga|comic|webtoon|novel reader)\b`, text) {
				return true, "anime_comic_manga_reader", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "shopping_ecommerce",
		DefaultSubgenre: "marketplace_general_retail",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(ecommerce|e-commerce|storefront|marketplace|shopping cart|online store|checkout|retail)\b`, text) ||
				hasAnyDep(deps, "shopify", "@shopify/", "woocommerce", "commerce") {
				return true, "marketplace_general_retail", 95
			}
			if regexMatch(`\b(fashion store|luxury apparel|clothing boutique)\b`, text) {
				return true, "vertical_fashion_luxury", 95
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "health_and_fitness",
		DefaultSubgenre: "running_gps_cycling_tracker",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(workout|fitness|gym|weight tracking|running tracker|gps tracker|cycling|baby tracker|nutrition)\b`, text) {
				return true, "running_gps_cycling_tracker", 95
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "travel_and_navigation",
		DefaultSubgenre: "flight_hotel_ota_booking",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(flight booking|hotel booking|ota|travel reservation|itinerary|trip planner)\b`, text) {
				return true, "flight_hotel_ota_booking", 95
			}
			if regexMatch(`\b(turn-by-turn|gps navigation|route planner|traffic alert)\b`, text) ||
				hasAnyDep(deps, "mapbox-gl", "maplibre-gl", "@react-google-maps") {
				return true, "flight_hotel_ota_booking", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "food_and_drink",
		DefaultSubgenre: "food_delivery_on_demand",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(food delivery|restaurant pickup|takeout|meal delivery)\b`, text) {
				return true, "food_delivery_on_demand", 95
			}
			if regexMatch(`\b(recipe manager|meal planner|cooking|ingredient|cookbook)\b`, text) {
				return true, "food_delivery_on_demand", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "education_and_learning",
		DefaultSubgenre: "language_learning_gamified",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(language learning|flashcards|vocabulary|spaced repetition|course platform|lms|quiz app)\b`, text) {
				return true, "language_learning_gamified", 95
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "social",
		DefaultSubgenre: "interest_community_forum",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(dating|matchmaking)\b`, text) {
				return true, "dating_matchmaking", 95
			}
			if regexMatch(`\b(community forum|discussion board|social network|microblog|feed reader)\b`, text) ||
				hasAnyDep(deps, "@atproto/", "activitypub") {
				return true, "interest_community_forum", 90
			}
			if regexMatch(`\b(ephemeral messaging|instant messaging|chat app|im client)\b`, text) ||
				hasAnyDep(deps, "socket.io-client", "matrix-js-sdk") {
				return true, "ephemeral_instant_messaging", 85
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "business",
		DefaultSubgenre: "project_agile_management",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(crm|sales pipeline|lead management|customer relationship)\b`, text) {
				return true, "crm_sales_pipeline", 95
			}
			if regexMatch(`\b(api client|api testing|api workspace)\b`, text) {
				return true, "project_agile_management", 90
			}
			if regexMatch(`\b(enterprise im|team chat|team messaging)\b`, text) {
				return true, "team_chat_collaboration", 90
			}
			if regexMatch(`\b(project management|agile workflow|kanban|issue tracker|sprint)\b`, text) {
				return true, "project_agile_management", 85
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "productivity",
		DefaultSubgenre: "note_taking_markdown",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(whiteboard|mindmap|mind mapping|flowchart|diagramming|brainstorm)\b`, text) ||
				hasAnyDep(deps, "reactflow", "@xyflow/", "mermaid") {
				return true, "mind_mapping_brainstorm", 95
			}
			if regexMatch(`\b(note taking|notes app|markdown editor|knowledge base|personal wiki)\b`, text) ||
				hasAnyDep(deps, "@tiptap/", "prosemirror", "lexical", "slate") {
				return true, "note_taking_markdown", 90
			}
			if regexMatch(`\b(todo|task management|gtd|checklist|habit tracker)\b`, text) {
				return true, "todo_task_management", 90
			}
			if regexMatch(`\b(pdf editor|office doc|pdf annotator|document viewer|medical viewer|dicom)\b`, text) ||
				hasAnyDep(deps, "pdfjs-dist", "pdf-lib") {
				return true, "office_doc_pdf_editor", 90
			}
			return false, "", 0
		},
	},
	{
		GenreID:         "utilities",
		DefaultSubgenre: "browser_web_utility",
		Test: func(text string, deps []string) (bool, string, int) {
			if regexMatch(`\b(vpn|proxy|wireguard|openvpn)\b`, text) {
				return true, "net_vpn_proxy", 95
			}
			if regexMatch(`\b(system cleaner|device booster|junk cleaner|cache clean)\b`, text) {
				return true, "system_cleaner_optimizer", 95
			}
			if regexMatch(`\b(web utility|devtools|online toolbox|url shortener|formatter|converter|calculator|telemetry|analytics)\b`, text) {
				return true, "browser_web_utility", 70
			}
			return true, "browser_web_utility", 10
		},
	},
}

func pickFeatureTagsForSubgenre(subObj SubgenreDef, combinedText string, depKeys []string) []TagItem {
	var allSubTags []TagItem
	if subObj.TagCategories != nil {
		for catKey, tagListRaw := range subObj.TagCategories {
			if list, ok := tagListRaw.([]interface{}); ok {
				for _, tRaw := range list {
					tagID := ""
					tagName := ""
					if s, ok := tRaw.(string); ok {
						tagID = s
						tagName = strings.ReplaceAll(s, "_", " ")
					} else if m, ok := tRaw.(map[string]interface{}); ok {
						if id, ok := m["tag_id"].(string); ok {
							tagID = id
						}
						if name, ok := m["name"].(string); ok {
							tagName = name
						} else {
							tagName = tagID
						}
					}
					if tagID != "" {
						allSubTags = append(allSubTags, TagItem{
							TagID:        tagID,
							Name:         tagName,
							Category:     catKey,
							CategoryName: CategoryDisplayNames[catKey],
						})
					}
				}
			}
		}
	}

	var matched []TagItem
	for _, t := range allSubTags {
		idKey := strings.ToLower(strings.ReplaceAll(t.TagID, "_", " "))
		nameKey := strings.ToLower(t.Name)

		isHit := strings.Contains(combinedText, strings.ToLower(t.TagID)) ||
			strings.Contains(combinedText, idKey) ||
			(nameKey != "" && strings.Contains(combinedText, nameKey))

		if !isHit {
			for _, d := range depKeys {
				if strings.Contains(idKey, d) || (len(d) >= 4 && strings.Contains(nameKey, d)) {
					isHit = true
					break
				}
			}
		}

		if isHit {
			exists := false
			for _, m := range matched {
				if m.TagID == t.TagID {
					exists = true
					break
				}
			}
			if !exists {
				matched = append(matched, t)
			}
		}
	}

	if len(matched) < 2 && subObj.TagCategories != nil {
		if coreListRaw, ok := subObj.TagCategories["core_features"].([]interface{}); ok {
			for _, tRaw := range coreListRaw {
				tagID := ""
				tagName := ""
				if s, ok := tRaw.(string); ok {
					tagID = s
					tagName = strings.ReplaceAll(s, "_", " ")
				} else if m, ok := tRaw.(map[string]interface{}); ok {
					if id, ok := m["tag_id"].(string); ok {
						tagID = id
					}
					if name, ok := m["name"].(string); ok {
						tagName = name
					} else {
						tagName = tagID
					}
				}
				if tagID != "" {
					exists := false
					for _, m := range matched {
						if m.TagID == tagID {
							exists = true
							break
						}
					}
					if !exists {
						matched = append(matched, TagItem{
							TagID:        tagID,
							Name:         tagName,
							Category:     "core_features",
							CategoryName: CategoryDisplayNames["core_features"],
						})
					}
				}
				if len(matched) >= 3 {
					break
				}
			}
		}
	}

	if len(matched) > 5 {
		return matched[:5]
	}
	return matched
}

type ProjectFacts struct {
	Name            string                 `json:"name"`
	Description     string                 `json:"description"`
	Keywords        []string               `json:"keywords"`
	Dependencies    map[string]interface{} `json:"dependencies"`
	DevDependencies map[string]interface{} `json:"devDependencies"`
	Framework       string                 `json:"framework"`
	Readme          map[string]string      `json:"readme"`
	I18n            map[string]interface{} `json:"i18n"`
	HtmlHead        map[string]string      `json:"htmlHead"`
}

func InferTaxonomy(facts ProjectFacts) TaxonomyResult {
	idx := BuildIndex()

	var depKeys []string
	for k := range facts.Dependencies {
		depKeys = append(depKeys, strings.ToLower(k))
	}
	for k := range facts.DevDependencies {
		depKeys = append(depKeys, strings.ToLower(k))
	}

	combinedText := strings.ToLower(fmt.Sprintf("%s %s %s %s %s %s",
		facts.Name,
		facts.Description,
		strings.Join(facts.Keywords, " "),
		facts.Framework,
		facts.Readme["title"]+" "+facts.Readme["description"],
		facts.HtmlHead["title"]+" "+facts.HtmlHead["description"],
	))

	bestGenreId := "utilities"
	bestSubgenreId := "browser_web_utility"
	highestScore := -1

	for _, rule := range GenreRules {
		matched, sub, score := rule.Test(combinedText, depKeys)
		if matched && score > highestScore {
			highestScore = score
			bestGenreId = rule.GenreID
			if sub != "" {
				bestSubgenreId = sub
			} else {
				bestSubgenreId = rule.DefaultSubgenre
			}
		}
	}

	v1 := ValidateTaxonomy(bestGenreId, bestSubgenreId, nil)
	if !v1.Valid {
		if sg, ok := idx.SubgenresMap[bestSubgenreId]; ok {
			bestGenreId = sg.GenreID
		} else {
			bestGenreId = "utilities"
			bestSubgenreId = "browser_web_utility"
		}
	}

	v2 := ValidateTaxonomy(bestGenreId, bestSubgenreId, nil)
	if !v2.Valid {
		return TaxonomyResult{IsValid: false}
	}

	currGenre := idx.GenresMap[bestGenreId]
	currSub := idx.SubgenresMap[bestSubgenreId]

	matchedTags := pickFeatureTagsForSubgenre(currSub, combinedText, depKeys)
	var tagIds []string
	for _, t := range matchedTags {
		tagIds = append(tagIds, t.TagID)
	}

	tagVal := ValidateTaxonomy(bestGenreId, bestSubgenreId, tagIds)
	var finalTags []TagItem
	for _, t := range matchedTags {
		for _, validID := range tagVal.ValidTagIDs {
			if t.TagID == validID {
				finalTags = append(finalTags, t)
				break
			}
		}
	}

	return TaxonomyResult{
		IsValid: true,
		Genre: &GenreInfo{
			ID:     currGenre.ID,
			Name:   currGenre.Name,
			NameZh: currGenre.NameZh,
			Type:   currGenre.Type,
		},
		Subgenre: &SubgenreInfo{
			ID:     currSub.ID,
			Name:   currSub.Name,
			NameZh: currSub.NameZh,
		},
		FeatureTags:   finalTags,
		FeatureTagIDs: tagVal.ValidTagIDs,
	}
}

func ResolveTaxonomyFromIDs(genreId, subgenreId string, tagIdList []string) TaxonomyResult {
	idx := BuildIndex()
	genre, hasGenre := idx.GenresMap[genreId]
	subgenre, hasSub := idx.SubgenresMap[subgenreId]

	if !hasGenre && hasSub {
		genre = idx.GenresMap[subgenre.GenreID]
		hasGenre = true
	}
	if !hasGenre {
		genre = idx.GenresMap["utilities"]
	}
	if !hasSub || subgenre.GenreID != genre.ID {
		subgenre = idx.SubgenresMap["browser_web_utility"]
		if subgenre.GenreID != genre.ID {
			for _, sg := range genre.Subgenres {
				subgenre = sg
				break
			}
		}
	}

	allowedTags := idx.SubgenreTagsMap[subgenre.ID]
	var featureTags []TagItem
	var validTagIds []string

	for _, tid := range tagIdList {
		if allowedTags != nil && allowedTags[tid] {
			t := idx.TagsMap[tid]
			featureTags = append(featureTags, t)
			validTagIds = append(validTagIds, t.TagID)
		}
	}

	return TaxonomyResult{
		IsValid: true,
		Genre: &GenreInfo{
			ID:     genre.ID,
			Name:   genre.Name,
			NameZh: genre.NameZh,
			Type:   genre.Type,
		},
		Subgenre: &SubgenreInfo{
			ID:     subgenre.ID,
			Name:   subgenre.Name,
			NameZh: subgenre.NameZh,
		},
		FeatureTags:   featureTags,
		FeatureTagIDs: validTagIds,
	}
}
