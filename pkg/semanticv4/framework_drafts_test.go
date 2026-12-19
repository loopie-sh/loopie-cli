package semanticv4

import (
	"os"
	"path/filepath"
	"testing"
)

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func TestDraftJSXExtractionAndContainerFiltering(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "locales", "en.json"), `{"cart":{"checkout":"Proceed to Checkout"}}`)
	resolver := NewI18nResolver(dir)

	src := `
import React from 'react';
import styled from 'styled-components';

const StyledAction = styled.button` + "`color: red;`" + `;
const StyledBox = styled.div` + "`padding: 8px;`" + `;
const DynamicLink = isExternal ? 'a' : 'div';

export function CheckoutPage() {
  return (
    <div className="layout-wrapper">
      <section className="hero">
        <span>Static Heading</span>
      </section>
      <FormItem label="Ignored Wrapper">
        <input type="checkbox" aria-label="Agree Terms" />
      </FormItem>
      <button onClick={handlePay}>{t('cart.checkout')}</button>
      <StyledAction onClick={handleSave}>Save</StyledAction>
      <StyledBox>Pure Styled Container</StyledBox>
      <DynamicLink href="/help">Help Center</DynamicLink>
      <div role="button" tabIndex={0} onClick={handleCustom}>Custom Role Button</div>
      <div onClick={handleBare}>Bare Div Without Role</div>
      <RadioButton label="Fast Shipping" />
    </div>
  );
}
`
	rows, _, _, _ := DraftJSXFile("src/CheckoutPage.tsx", src, nil, resolver, nil, nil)

	byName := make(map[string]DraftControl)
	for _, r := range rows {
		byName[r.Name] = r
		if r.Tag == "section" || r.Tag == "span" || r.Tag == "FormItem" || r.Tag == "StyledBox" {
			t.Errorf("pure container %q was wrongly drafted as %q", r.Tag, r.Kind)
		}
		if r.Tag == "div" && r.Name == "Bare Div Without Role" {
			t.Errorf("unaddressable bare div was wrongly drafted")
		}
	}

	if c, ok := byName["Proceed to Checkout"]; !ok || c.Kind != "button" || c.NameSource != "i18n_dict" {
		t.Errorf("expected i18n button 'Proceed to Checkout' (i18n_dict), got %+v (ok=%v)", c, ok)
	}
	if c, ok := byName["Agree Terms"]; !ok || c.Kind != "switch" {
		t.Errorf("expected checkbox input 'Agree Terms' -> switch, got %+v (ok=%v)", c, ok)
	}
	if c, ok := byName["Save"]; !ok || c.Kind != "button" {
		t.Errorf("expected StyledAction 'Save' -> button, got %+v (ok=%v)", c, ok)
	}
	if c, ok := byName["Help Center"]; !ok || c.Kind != "link" {
		t.Errorf("expected DynamicLink 'Help Center' -> link, got %+v (ok=%v)", c, ok)
	}
	if c, ok := byName["Custom Role Button"]; !ok || c.Kind != "interaction" {
		t.Errorf("expected role=button div 'Custom Role Button' -> interaction, got %+v (ok=%v)", c, ok)
	}
	if c, ok := byName["Fast Shipping"]; !ok || c.Kind != "switch" {
		t.Errorf("expected RadioButton 'Fast Shipping' -> switch, got %+v (ok=%v)", c, ok)
	}
}

func TestDraftVueControlsAndInputTypes(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "locales", "en.json"), `{"form":{"submit":"Submit Order"}}`)
	resolver := NewI18nResolver(dir)

	vueSrc := `
<template>
  <div class="container">
    <el-form>
      <el-form-item label="Name">
        <el-input v-model="name" placeholder="Enter Name" />
      </el-form-item>
      <el-button @click="onSubmit">{{ $t('form.submit') }}</el-button>
      <a-button v-on:click="onCancel">Cancel</a-button>
      <el-radio-button label="Option A" />
      <input type="checkbox" aria-label="Remember Me" />
      <input :type="dynamicType" aria-label="Dynamic Field" />
      <van-cell is-link to="/profile" title="Profile" />
      <div class="pure-box">Just Text</div>
      <div @click="onCardClick">Clickable Card</div>
    </el-form>
  </div>
</template>
<script setup>
const dummy = "<button>Inside Script Should Be Ignored</button>";
</script>
`
	rows := DraftVueFile("src/OrderForm.vue", vueSrc, resolver, nil)

	found := make(map[string]DraftControl)
	for _, r := range rows {
		found[r.Name] = r
		if r.Tag == "el-form" || r.Tag == "el-form-item" {
			t.Errorf("passive Vue wrapper %q should not be drafted", r.Tag)
		}
		if r.Name == "Inside Script Should Be Ignored" {
			t.Errorf("script content leaked into Vue template drafting")
		}
		if r.Name == "Just Text" {
			t.Errorf("pure container div was wrongly drafted")
		}
	}

	checks := []struct {
		name       string
		wantKind   string
		wantSource string
	}{
		{"Enter Name", "input", ""},
		{"Submit Order", "button", "i18n_dict"},
		{"Cancel", "button", ""},
		{"Option A", "switch", ""},
		{"Remember Me", "switch", ""},
		{"Dynamic Field", "input", ""},
		{"Profile", "link", ""},
		{"Clickable Card", "interaction", ""},
	}
	for _, tc := range checks {
		got, ok := found[tc.name]
		if !ok {
			t.Errorf("missing expected Vue control %q", tc.name)
			continue
		}
		if got.Kind != tc.wantKind {
			t.Errorf("control %q: got kind=%q, want %q", tc.name, got.Kind, tc.wantKind)
		}
		if tc.wantSource != "" && got.NameSource != tc.wantSource {
			t.Errorf("control %q: got name_source=%q, want %q", tc.name, got.NameSource, tc.wantSource)
		}
	}
}

func TestDraftSvelteControlsAndElement(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "src", "components", "VolumeSlider.svelte"), `
<script>
  export let value = 50;
</script>
<div role="slider" tabindex="0" aria-label="Volume" on:keydown={onKey}></div>
`)
	mustWriteFile(t, filepath.Join(dir, "src", "App.svelte"), `
<script>
  import VolumeSlider from './components/VolumeSlider.svelte';
  const asLink = true;
</script>
<main>
  <VolumeSlider value={30} />
  <button on:click={play}>Play</button>
  <svelte:element this={asLink ? 'a' : 'span'} href="/docs">Docs</svelte:element>
  <div class="wrapper">Static</div>
</main>
`)

	res, err := ScanProject(dir, ScanOptions{IncludeSvelte: true})
	if err != nil {
		t.Fatalf("ScanProject failed: %v", err)
	}
	if res.PureContainerMislabeled != 0 {
		t.Errorf("expected 0 pure container mislabels, got %d", res.PureContainerMislabeled)
	}
	if err := res.Conservation.Validate(); err != nil {
		t.Errorf("conservation ledger invalid: %v", err)
	}

	hasPlay, hasDocs := false, false
	for _, c := range res.Controls {
		if c.Name == "Play" && c.Kind == "button" {
			hasPlay = true
		}
		if c.Name == "Docs" && c.Kind == "link" {
			hasDocs = true
		}
	}
	if !hasPlay || !hasDocs {
		t.Errorf("missing Svelte controls: hasPlay=%v hasDocs=%v", hasPlay, hasDocs)
	}
}

func TestDraftAstroFrontmatterAndTemplate(t *testing.T) {
	astroSrc := `---
const separator = "---";
const Tag = isLink ? 'a' : 'div';
const title = "<button>Frontmatter Fake</button>";
---
<header>
  <a href="/blog">Blog</a>
  <Tag href="/about">About Us</Tag>
  <button onclick="openMenu()">Menu</button>
  <input type="range" aria-label="Zoom" />
  <div class="spacer">Pure Spacer</div>
</header>
<script>
  const x = "<button>Script Fake</button>";
</script>
`
	rows := DraftAstroFile("src/pages/index.astro", astroSrc, nil, nil)

	found := make(map[string]DraftControl)
	for _, r := range rows {
		found[r.Name] = r
		if r.Name == "Frontmatter Fake" || r.Name == "Script Fake" || r.Name == "Pure Spacer" {
			t.Errorf("unexpected Astro control drafted: %+v", r)
		}
	}
	if found["Blog"].Kind != "link" {
		t.Errorf("expected Blog -> link, got %+v", found["Blog"])
	}
	if found["About Us"].Kind != "link" {
		t.Errorf("expected dynamic Tag About Us -> link, got %+v", found["About Us"])
	}
	if found["Menu"].Kind != "button" {
		t.Errorf("expected Menu -> button, got %+v", found["Menu"])
	}
	if found["Zoom"].Kind != "slider" {
		t.Errorf("expected Zoom -> slider, got %+v", found["Zoom"])
	}
}

func TestDraftHTMLAndAngularTemplate(t *testing.T) {
	htmlSrc := `<!DOCTYPE html>
<html>
<body>
  <div class="layout">Plain Container</div>
  <button (click)="save()">Save Changes</button>
  <input [(ngModel)]="email" placeholder="Email Address" />
  <input type="hidden" name="csrf" value="abc" />
  <input type="image" alt="Submit Icon" />
  <a>Empty Anchor</a>
  <a (click)="openHelp()">Help Modal</a>
  <a [href]="docsUrl">Documentation</a>
  <table>
    <tr>
      <td>Enable Dark Mode</td>
      <td><input type="checkbox" /></td>
    </tr>
  </table>
</body>
</html>
`
	rows := DraftHTMLFile("src/app/settings.component.html", htmlSrc, nil, nil)

	found := make(map[string]DraftControl)
	for _, r := range rows {
		found[r.Name] = r
		if r.Tag == "div" || r.Name == "Empty Anchor" || r.Name == "csrf" {
			t.Errorf("unexpected HTML/Angular control drafted: %+v", r)
		}
	}

	if found["Save Changes"].Kind != "button" || !found["Save Changes"].HasEvent {
		t.Errorf("expected Angular (click) button, got %+v", found["Save Changes"])
	}
	if found["Email Address"].Kind != "input" || !found["Email Address"].HasEvent {
		t.Errorf("expected Angular [(ngModel)] input, got %+v", found["Email Address"])
	}
	if found["Help Modal"].Kind != "button" {
		t.Errorf("expected <a> without href + (click) -> button, got %+v", found["Help Modal"])
	}
	if found["Documentation"].Kind != "link" {
		t.Errorf("expected <a [href]> -> link, got %+v", found["Documentation"])
	}
	if c, ok := found["Enable Dark Mode"]; !ok || c.Kind != "switch" || c.NameSource != "table_row_text" {
		t.Errorf("expected table row checkbox named 'Enable Dark Mode' (table_row_text), got %+v (ok=%v)", c, ok)
	}
}

func TestScanProjectConservationAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "index.html"), `<html><body><button onclick="go()">Start</button><div class="box">Text</div></body></html>`)
	mustWriteFile(t, filepath.Join(dir, "app.js"), `export const helper = () => 42;`)
	mustWriteFile(t, filepath.Join(dir, "vendor.min.js"), `var a=1;var b=2;`)

	beforeEntries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir before: %v", err)
	}

	res, err := ScanProject(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanProject failed: %v", err)
	}

	afterEntries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir after: %v", err)
	}
	if len(beforeEntries) != len(afterEntries) {
		t.Fatalf("ScanProject modified target directory: before=%d after=%d", len(beforeEntries), len(afterEntries))
	}

	if err := res.Conservation.Validate(); err != nil {
		t.Errorf("conservation ledger failed validation: %v", err)
	}
	if res.Conservation.SilentSkipped != 0 {
		t.Errorf("expected silent_skipped=0, got %d", res.Conservation.SilentSkipped)
	}
	if res.Conservation.Expected != res.Conservation.Processed {
		t.Errorf("expected == processed failed: %+v", res.Conservation)
	}
	if res.PureContainerMislabeled != 0 {
		t.Errorf("expected 0 pure container mislabels, got %d", res.PureContainerMislabeled)
	}
	if len(res.Controls) != 1 || res.Controls[0].Name != "Start" {
		t.Errorf("expected 1 HTML control 'Start', got %+v", res.Controls)
	}
}
