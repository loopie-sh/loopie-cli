package semanticv4

import (
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/evidence"
)

func TestInspectStaticEvidenceNativeNoopLogBubblingAndUnknown(t *testing.T) {
	src := `import React from 'react';
export function Demo(props: any) {
  const handleSave = () => {
    saveItem();
    notifyDone();
  };
  const onRowClick = () => {
    selectRow();
    openDrawer();
  };
  const idx = 0;
  return (
    <section>
      <button onClick={handleSave}>Save</button>
      <button onClick={() => {}}>Empty button</button>
      <button onClick={() => console.log(1)}>Log button</button>
      <div onClick={onRowClick}><button>Edit</button></div>
      <div tabIndex={idx}>Dynamic focus</div>
      <button onClick={props.onAction}>Unresolved callback</button>
      <CustomButton {...props}>Forwarding button</CustomButton>
    </section>
  );
}
`
	findTag := func(sub string) int {
		idx := strings.Index(src, sub)
		if idx < 0 {
			t.Fatalf("substring %q not found in test fixture", sub)
		}
		return NewRuneIndex(src).ByteToRune(idx)
	}

	// 1. Native <button onClick={handleSave}> -> confirmed_interactive, NeedsRuntimeVerify=false
	rSave := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<button onClick={handleSave}>`), nil)
	if rSave.Verdict != "high" {
		t.Fatalf("handleSave button: got verdict=%q, want high (detail=%+v)", rSave.Verdict, rSave)
	}
	if rSave.ThreeEvidence.ClickBinding != evidence.EvidenceStateConfirmed ||
		rSave.ThreeEvidence.InteractiveRole != evidence.EvidenceStateConfirmed ||
		rSave.ThreeEvidence.KeyboardFocusable != evidence.EvidenceStateConfirmed {
		t.Fatalf("handleSave button: expected all 3 evidence confirmed, got %+v", rSave.ThreeEvidence)
	}
	if rSave.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive || rSave.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("handleSave button: expected confirmed_interactive & NeedsRuntimeVerify=false, got %+v", rSave.ThreeEvidence)
	}
	if err := rSave.ThreeEvidence.Validate(); err != nil {
		t.Fatalf("handleSave ThreeEvidence.Validate() failed: %v", err)
	}

	// 2. noop (() => {}) -> display_only
	rNoop := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<button onClick={() => {}}>Empty button`), nil)
	if rNoop.ClickBinding.HandlerKind != "noop" || rNoop.Verdict != "low" {
		t.Fatalf("noop button: got kind=%q verdict=%q, want noop/low", rNoop.ClickBinding.HandlerKind, rNoop.Verdict)
	}
	if rNoop.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly || rNoop.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("noop button: expected display_only, got %+v", rNoop.ThreeEvidence)
	}

	// 3. log (() => console.log(1)) -> display_only
	rLog := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<button onClick={() => console.log(1)}>`), nil)
	if rLog.ClickBinding.HandlerKind != "log" || rLog.Verdict != "low" {
		t.Fatalf("log button: got kind=%q verdict=%q, want log/low", rLog.ClickBinding.HandlerKind, rLog.Verdict)
	}
	if rLog.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly || rLog.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("log button: expected display_only, got %+v", rLog.ThreeEvidence)
	}

	// 4. Bubbling container <div onClick={onRowClick}><button>Edit</button></div>
	// Iron law: bubbling_container == true && StaticStatus == display_only && NEVER confirmed_interactive
	rBubble := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<div onClick={onRowClick}>`), nil)
	if !rBubble.BubbleContainer || !rBubble.ThreeEvidence.BubblingContainer {
		t.Fatalf("bubbling container: expected bubble_container=true, got %+v", rBubble)
	}
	if rBubble.Verdict != "container" || rBubble.ContainerFlag != "container_with_bubbling" {
		t.Fatalf("bubbling container: got verdict=%q flag=%q, want container/container_with_bubbling", rBubble.Verdict, rBubble.ContainerFlag)
	}
	if rBubble.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly || rBubble.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("bubbling container iron law violated: got %+v", rBubble.ThreeEvidence)
	}

	// 5. Dynamic tabIndex={idx} -> unknown + NeedsRuntimeVerify=true
	rDynTab := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<div tabIndex={idx}>`), nil)
	if rDynTab.KeyboardFocus.Focusable != nil || rDynTab.KeyboardFocus.Reason != "dynamic_props" {
		t.Fatalf("dynamic tabIndex: expected focusable=nil dynamic_props, got %+v", rDynTab.KeyboardFocus)
	}
	if rDynTab.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !rDynTab.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("dynamic tabIndex: expected unknown + NeedsRuntimeVerify=true, got %+v", rDynTab.ThreeEvidence)
	}

	// 6. Unresolved onClick={props.onAction} -> unknown + NeedsRuntimeVerify=true
	rUnres := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<button onClick={props.onAction}>`), nil)
	if rUnres.ClickBinding.HandlerResolved != "unknown" {
		t.Fatalf("unresolved onClick: expected handler_resolved=unknown, got %+v", rUnres.ClickBinding)
	}
	if rUnres.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !rUnres.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("unresolved onClick: expected unknown + NeedsRuntimeVerify=true, got %+v", rUnres.ThreeEvidence)
	}

	// 7. Custom component with {...props} -> unknown + NeedsRuntimeVerify=true
	rSpread := InspectStaticEvidence("src/Demo.tsx", src, findTag(`<CustomButton {...props}>`), nil)
	if rSpread.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !rSpread.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("spread custom component: expected unknown + NeedsRuntimeVerify=true, got %+v", rSpread.ThreeEvidence)
	}

	// 8. Assemble EvidenceIndexV3 and verify runtime_verify_queue + ValidateContract()
	reports := []struct {
		name   string
		tag    string
		kind   string
		report StaticEvidenceReport
	}{
		{"Save", "button", "button", rSave},
		{"Empty button", "button", "button", rNoop},
		{"Log button", "button", "button", rLog},
		{"Row container", "div", "interaction", rBubble},
		{"Dynamic focus", "div", "interaction", rDynTab},
		{"Unresolved callback", "button", "button", rUnres},
		{"Forwarding button", "CustomButton", "button", rSpread},
	}

	controls := make([]evidence.ControlEvidenceV3, 0, len(reports))
	confirmedCnt, unknownCnt, displayCnt := 0, 0, 0
	for i, item := range reports {
		dc := DraftControl{
			File:         "src/Demo.tsx",
			Line:         item.report.Loc.StartLine,
			EndLine:      item.report.Loc.EndLine,
			Tag:          item.tag,
			Kind:         item.kind,
			Name:         item.name,
			SourceOffset: i + 1,
		}
		ctrl := BuildControlEvidenceV3(dc, item.report, nil)
		controls = append(controls, ctrl)
		switch item.report.ThreeEvidence.StaticStatus {
		case evidence.StaticStatusConfirmedInteractive:
			confirmedCnt++
		case evidence.StaticStatusUnknown:
			unknownCnt++
		case evidence.StaticStatusDisplayOnly:
			displayCnt++
		}
	}

	ledger, err := BuildConservationLedger(ConservationLedgerInput{
		ConfirmedInteractive: confirmedCnt,
		UnknownQueued:        unknownCnt,
		DisplayOnly:          displayCnt,
	})
	if err != nil {
		t.Fatalf("BuildConservationLedger failed: %v", err)
	}

	idx, err := AssembleEvidenceIndexV3(
		"demo-app",
		"Demo App",
		"2026-12-06T00:00:00Z",
		"abc123def456",
		ledger,
		evidence.ProjectIdentity{Framework: "vite-react"},
		nil,
		controls,
	)
	if err != nil {
		t.Fatalf("AssembleEvidenceIndexV3 ValidateContract failed: %v", err)
	}
	if len(idx.RuntimeVerifyQueue) != 3 {
		t.Fatalf("expected 3 controls in runtime_verify_queue (dynTab, unresolved, spread), got %d: %v",
			len(idx.RuntimeVerifyQueue), idx.RuntimeVerifyQueue)
	}
}

func TestLocateDraftAnchorDuplicateLineError(t *testing.T) {
	text := "export const X = () => <div><Btn {...p} /><Btn {...p} /></div>;\n"
	row := DraftControl{
		File:   "src/X.tsx",
		Line:   1,
		Tag:    "Btn",
		Kind:   "button",
		Name:   "Btn",
		Anchor: "<Btn {...p} />",
		// SourceOffset intentionally 0 to trigger line-fallback ambiguity check
	}
	if _, problem := LocateDraftAnchor(text, row); !strings.Contains(problem, "occurs 2 times") {
		t.Fatalf("expected duplicate-line locate error, got %q", problem)
	}
}
