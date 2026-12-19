package extractor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractInteractiveElementsFiltersNonInteractiveComponents(t *testing.T) {
	code := `<div class="layout"><Metadata /><Spinner /><Footer /><div>Loading</div><Button onClick={save}>Save</Button><a href="/checkout">Checkout</a><input placeholder="Email" /></div>`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/page.tsx", nil)
	if len(elements) != 3 {
		t.Fatalf("expected only button, link, and input, got %#v", elements)
	}
	if elements[0].Tag != "Button" || elements[1].Tag != "a" || elements[2].Tag != "input" {
		t.Fatalf("unexpected interactive elements: %#v", elements)
	}
}

func TestExtractInteractiveElementsKeepsExplicitCustomActions(t *testing.T) {
	code := `<Metadata /><ToolbarItem /><IconButton aria-label="Zoom in" /><Item /><SkeletonLineItem /><div role="button">Open</div><widget data-action="export" />`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/canvas.tsx", nil)
	if len(elements) != 4 {
		t.Fatalf("expected explicit custom actions, got %#v", elements)
	}
	for _, element := range elements {
		if element.Tag == "Metadata" {
			t.Fatalf("non-interactive metadata component was extracted: %#v", elements)
		}
	}
}

func TestExtractInteractiveElementsSkipsTypeParameters(t *testing.T) {
	code := `const state: ButtonState<GamepadButton> = new ButtonState(); function view() { return <Button onClick={save}>Save</Button> }`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/game.tsx", nil)
	if len(elements) != 1 || elements[0].Tag != "Button" {
		t.Fatalf("expected only JSX button, got %#v", elements)
	}
}

func TestExtractInteractiveElementsVueInterpolationClean(t *testing.T) {
	code := `
<template>
  <button @click="save">{{ $t('tools.base64-file-converter.title') }}</button>
  <button @click="copy">{{ $t('common.copy_result') }}</button>
  <button @click="run">{{ actionName }}</button>
</template>
`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/test.vue", nil)
	if len(elements) != 3 {
		t.Fatalf("expected 3 buttons, got %d", len(elements))
	}

	// Should not leak mustache braces or raw interpolation expressions
	for _, el := range elements {
		if strings.Contains(el.Text, "{{") || strings.Contains(el.Text, "}}") || strings.Contains(el.Text, "$t") {
			t.Errorf("interpolation leaked into button text: %s", el.Text)
		}
	}

	if elements[0].Text != "Title" && !strings.Contains(elements[0].Text, "Base64") {
		// When no dictionary loaded, fallback formats slug
		if elements[0].Text != "Title" {
			t.Errorf("expected Title, got %s", elements[0].Text)
		}
	}
}

func TestExtractInteractiveElementsFiltersEmptyControls(t *testing.T) {
	code := `
<template>
  <button></button>
  <button class="empty-btn" @click="noop"></button>
  <button>Real Action</button>
  <button aria-label="Aria Action"></button>
</template>
`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/test.vue", nil)
	// The purely empty button with no handler/aria-label is filtered out.
	// The other 3 (with handler, text, and aria-label) are preserved.
	if len(elements) != 3 {
		t.Fatalf("expected 3 valid buttons, got %d: %#v", len(elements), elements)
	}
	if elements[0].Text != "Noop" && elements[0].Text != "Action Button" {
		t.Errorf("expected Noop or Action Button for button with handler, got %s", elements[0].Text)
	}
	if elements[1].Text != "Real Action" {
		t.Errorf("expected Real Action, got %s", elements[1].Text)
	}
	if elements[2].Text != "Aria Action" {
		t.Errorf("expected Aria Action, got %s", elements[2].Text)
	}
}

func TestExtractInteractiveElementsIconAndHandlerPreservation(t *testing.T) {
	code := `
<div class="cart-actions">
  <button class="cart-btn" onClick={addToCart}><IconShoppingCart /></button>
  <button onClick={handleRemove}><IconTrash /></button>
  <button @click="toggleFavorite"></button>
  <a href="/checkout"><IconArrowRight /></a>
  <div><button></button></div>
</div>
`
	elements := ExtractInteractiveElementsWithCatalog(code, "src/Cart.tsx", nil)
	// Purely empty <button></button> is filtered; the 4 with handlers/icons/nav are preserved
	if len(elements) != 4 {
		t.Fatalf("expected 4 interactive elements with icons/handlers, got %d: %#v", len(elements), elements)
	}

	// First should extract Shopping Cart (or Add To Cart)
	if !strings.Contains(elements[0].Text, "Shopping Cart") && !strings.Contains(elements[0].Text, "Add To Cart") {
		t.Errorf("expected Shopping Cart or Add To Cart, got %s", elements[0].Text)
	}
	// Second should extract Trash or Handle Remove
	if !strings.Contains(elements[1].Text, "Trash") && !strings.Contains(elements[1].Text, "Remove") {
		t.Errorf("expected Trash or Remove, got %s", elements[1].Text)
	}
	// Third should extract Toggle Favorite
	if !strings.Contains(elements[2].Text, "Toggle Favorite") {
		t.Errorf("expected Toggle Favorite, got %s", elements[2].Text)
	}
	// Fourth is nav link
	if elements[3].RoleType != "link" {
		t.Errorf("expected link role, got %s", elements[3].RoleType)
	}
}

func TestExtractPageSkeleton(t *testing.T) {
	code := `
<template>
  <h1>Base64 File Converter</h1>
  <c-card title="Base64 to file">
    <c-input-text label="File Name" placeholder="Download filename" />
    <c-input-text label="Extension" placeholder="Extension" />
    <c-button @click="download">Download file</c-button>
  </c-card>
  <c-card title="File to base64">
    <c-input-text placeholder="File in base64 will be here" />
  </c-card>
</template>
`
	skel := ExtractPageSkeletonWithCatalog(code, "src/tools/base64/test.vue", nil)
	if len(skel.Headings) != 1 || skel.Headings[0] != "Base64 File Converter" {
		t.Errorf("unexpected headings: %#v", skel.Headings)
	}
	if len(skel.CardTitles) != 2 || skel.CardTitles[0] != "Base64 to file" || skel.CardTitles[1] != "File to base64" {
		t.Errorf("unexpected card titles: %#v", skel.CardTitles)
	}
	if len(skel.FormLabels) != 2 || skel.FormLabels[0] != "File Name" || skel.FormLabels[1] != "Extension" {
		t.Errorf("unexpected form labels: %#v", skel.FormLabels)
	}
	if len(skel.Placeholders) != 3 {
		t.Errorf("expected 3 placeholders, got %#v", skel.Placeholders)
	}
	if skel.ToolMeta["network"] != "unknown" {
		t.Errorf("expected unknown, got %s", skel.ToolMeta["network"])
	}

	// Explicit offline marker
	offlineCode := `<template><div>pure client calculation <!-- offline_only --></div></template>`
	offlineSkel := ExtractPageSkeletonWithCatalog(offlineCode, "src/offline.vue", nil)
	if offlineSkel.ToolMeta["network"] != "offline_only" {
		t.Errorf("expected offline_only for explicit marker, got %s", offlineSkel.ToolMeta["network"])
	}

	// Network required
	networkCode := `<template><button @click="fetch('/api/data')">Fetch</button></template>`
	networkSkel := ExtractPageSkeletonWithCatalog(networkCode, "src/network.vue", nil)
	if networkSkel.ToolMeta["network"] != "network_required" {
		t.Errorf("expected network_required for fetch call, got %s", networkSkel.ToolMeta["network"])
	}
}

func TestI18nResolution(t *testing.T) {
	cat := NewI18nCatalog()
	cat.Dict["tools.base64-file-converter.title"] = "Base64 File Converter"
	cat.Dict["tools.base64-file-converter.description"] = "Convert a file to base64"

	res := cat.ResolveI18nKey("tools.base64-file-converter.title")
	if res != "Base64 File Converter" {
		t.Fatalf("expected 'Base64 File Converter', got '%s'", res)
	}

	clean := cleanSemanticTextWithCatalog(`$t("tools.base64-file-converter.title")`, cat)
	if clean != "Base64 File Converter" {
		t.Fatalf("expected 'Base64 File Converter', got '%s'", clean)
	}
}

func TestLoadI18nAndToolsFixtureProject(t *testing.T) {
	projDir := t.TempDir()
	localesDir := filepath.Join(projDir, "locales")
	toolDir := filepath.Join(projDir, "src", "tools", "base64-file-converter")
	if err := os.MkdirAll(localesDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(toolDir, 0755); err != nil {
		t.Fatal(err)
	}

	enYml := `tools:
  base64-file-converter:
    title: "Base64 File Converter"
    description: "Convert files to and from Base64 strings"
`
	if err := os.WriteFile(filepath.Join(localesDir, "en.yml"), []byte(enYml), 0644); err != nil {
		t.Fatal(err)
	}

	toolsIndex := `import { tool as base64FileConverter } from './base64-file-converter';
export const toolsByCategory = [
  { name: 'Converter', components: [base64FileConverter] },
];
`
	if err := os.WriteFile(filepath.Join(projDir, "src", "tools", "index.ts"), []byte(toolsIndex), 0644); err != nil {
		t.Fatal(err)
	}

	toolDef := `export const tool = defineTool({
  name: translate('tools.base64-file-converter.title'),
  path: '/base64-file-converter',
  description: translate('tools.base64-file-converter.description'),
  keywords: ['base64', 'converter'],
});
`
	if err := os.WriteFile(filepath.Join(toolDir, "index.ts"), []byte(toolDef), 0644); err != nil {
		t.Fatal(err)
	}

	cat := NewI18nCatalog()
	cat.LoadI18n(projDir)
	defs := cat.LoadToolDefinitions(projDir)
	if len(defs) == 0 {
		t.Fatalf("expected tool definitions to be loaded from fixture")
	}
	base64Meta, ok := cat.GetToolMeta("/base64-file-converter")
	if !ok {
		t.Fatalf("expected /base64-file-converter to be defined")
	}
	if !strings.Contains(base64Meta.Name, "Base64") {
		t.Fatalf("expected Base64 in name, got %s", base64Meta.Name)
	}
	if base64Meta.Category != "Converter" {
		t.Fatalf("expected Converter category, got %s", base64Meta.Category)
	}
}

func TestJSXExtractorApostropheSelfClosingAndDedup(t *testing.T) {
	code := `
export function CheckoutForm({ count }: { count: number }) {
  return (
    <div>
      <p>Don't forget to check your cart before paying.</p>
      <Button label="First" />
      <button onClick={() => submitOrder(a > b)}>Submit</button>
      <button onClick={handleDelete}>Delete</button>
      <button onClick={handleDeleteItem}>Delete</button>
      <button onClick={saveFrench}>Enregistrer les paramètres</button>
    </div>
  );
}
`
	elems := ExtractInteractiveElementsWithCatalog(code, "CheckoutForm.tsx", nil)
	texts := make([]string, 0, len(elems))
	for _, e := range elems {
		texts = append(texts, e.Text)
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"First", "Submit", "Enregistrer les paramètres"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q to be extracted after apostrophe/self-closing/arrow expression, got %v", want, texts)
		}
	}
	deleteCount := 0
	for _, e := range elems {
		if e.Text == "Delete" {
			deleteCount++
		}
	}
	if deleteCount != 2 {
		t.Fatalf("expected both Delete buttons without explicit id on different lines to be preserved, got %d (%v)", deleteCount, texts)
	}
}

func TestRequestedLocaleOverridesEnglishOnlyForAvailableKeys(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "locales")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"en.json": "{\"save\":\"Save\",\"open\":\"Open\"}", "fr.json": "{\"save\":\"Enregistrer\"}", "de.json": "{\"save\":\"Speichern\"}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for lang, want := range map[string]string{"fr": "Enregistrer", "de": "Speichern", "": "Save"} {
		cat := NewI18nCatalog()
		cat.LoadI18n(root, lang)
		if cat.ResolveI18nKey("save") != want || cat.ResolveI18nKey("open") != "Open" {
			t.Errorf("unexpected catalog for %q: %v", lang, cat.Dict)
		}
	}
}
