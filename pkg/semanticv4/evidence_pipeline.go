package semanticv4

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/evidence"
)

// ThreeEvidenceSummary aggregates the static three-evidence classification over
// a set of controls. Missing or unknown dimensions are never coerced into zeros
// by callers that treat the summary as a degradation signal.
type ThreeEvidenceSummary struct {
	ConfirmedInteractive    int `json:"confirmed_interactive"`
	Unknown                 int `json:"unknown"`
	DisplayOnly             int `json:"display_only"`
	BubblingContainer       int `json:"bubbling_container"`
	RuntimeVerifyQueueCount int `json:"runtime_verify_queue_count"`
}

// SummarizeThreeEvidenceFromControls counts static three-evidence states from
// an EvidenceIndexV3 control list.
func SummarizeThreeEvidenceFromControls(controls []evidence.ControlEvidenceV3, queueLen int) ThreeEvidenceSummary {
	var s ThreeEvidenceSummary
	for _, c := range controls {
		if c.ThreeEvidence.BubblingContainer {
			s.BubblingContainer++
		}
		switch c.ThreeEvidence.StaticStatus {
		case evidence.StaticStatusConfirmedInteractive:
			s.ConfirmedInteractive++
		case evidence.StaticStatusUnknown:
			s.Unknown++
		case evidence.StaticStatusDisplayOnly:
			s.DisplayOnly++
		}
	}
	s.RuntimeVerifyQueueCount = queueLen
	return s
}

// BuildEvidenceIndexV3 runs the pure Go semanticv4 static pipeline read-only on
// scanDir and assembles a contract-validated EvidenceIndexV3.
func BuildEvidenceIndexV3(scanDir, appID, appName, framework string) (*evidence.EvidenceIndexV3, *ScanResult, ThreeEvidenceSummary, error) {
	scanRes, err := ScanProject(scanDir, ScanOptions{})
	if err != nil {
		return nil, nil, ThreeEvidenceSummary{}, fmt.Errorf("semanticv4 scan project: %w", err)
	}

	fileHashes := make(map[string]string, len(scanRes.Inventory.Files))
	for _, f := range scanRes.Inventory.Files {
		fileHashes[NormalizeRelPath(f.Path)] = f.SHA256
	}

	routes := make([]evidence.RouteEvidence, 0, len(scanRes.Inventory.Routes))
	routeByFile := make(map[string]string, len(scanRes.Inventory.Routes))
	for _, rc := range scanRes.Inventory.Routes {
		normFile := NormalizeRelPath(rc.EntryFile)
		ch := fileHashes[normFile]
		if ch == "" {
			sum := sha256.Sum256([]byte(rc.Path + "\x00" + normFile))
			ch = hex.EncodeToString(sum[:8])
		}
		re := rc.ToRouteEvidence(ch)
		routes = append(routes, re)
		if normFile != "" && routeByFile[normFile] == "" {
			routeByFile[normFile] = rc.Path
		}
	}
	if len(routes) == 0 && len(scanRes.Controls) > 0 {
		firstFile := NormalizeRelPath(scanRes.Controls[0].File)
		sum := sha256.Sum256([]byte("/\x00" + firstFile))
		routes = append(routes, evidence.RouteEvidence{
			EvidenceID:  "route:" + hex.EncodeToString(sum[:8]),
			RoutePath:   "/",
			RouteName:   "root",
			RouterType:  string(scanRes.Inventory.Framework),
			FilePath:    firstFile,
			LineRange:   [2]int{1, 1},
			ContentHash: fileHashes[firstFile],
		})
	}

	fileTexts := make(map[string]string)
	controls := make([]evidence.ControlEvidenceV3, 0, len(scanRes.Controls))
	for _, dc := range scanRes.Controls {
		rel := NormalizeRelPath(dc.File)
		text, ok := fileTexts[rel]
		if !ok {
			raw, rerr := os.ReadFile(filepath.Join(scanDir, filepath.FromSlash(rel)))
			if rerr != nil {
				text = dc.Anchor
			} else {
				text = NormalizeText(raw)
			}
			fileTexts[rel] = text
		}
		rep := InspectDraftControlEvidence(rel, text, dc, nil)
		ctrl := BuildControlEvidenceV3(dc, rep, nil)
		if rp := routeByFile[rel]; rp != "" {
			ctrl.RoutePath = rp
		} else {
			ctrl.RoutePath = "/"
		}
		ctrl.ContentHash = evidence.ComputeContentHash(ctrl.EvidenceID, ctrl.SourceLoc, ctrl.Tag, ctrl.StaticText, "")
		controls = append(controls, ctrl)
	}

	summary := SummarizeThreeEvidenceFromControls(controls, 0)
	ledger, err := BuildConservationLedger(ConservationLedgerInput{
		ConfirmedInteractive: summary.ConfirmedInteractive,
		UnknownQueued:        summary.Unknown,
		DisplayOnly:          summary.DisplayOnly,
		UnreferencedFile:     scanRes.Conservation.UnreferencedFile,
		Gated:                scanRes.Conservation.Gated,
	})
	if err != nil {
		return nil, scanRes, ThreeEvidenceSummary{}, err
	}

	fw := strings.TrimSpace(framework)
	if fw == "" {
		fw = string(scanRes.Inventory.Framework)
	}
	idSum := sha256.Sum256([]byte(appID + "\x00" + fw + "\x00" + scanRes.Inventory.SourceTreeHash))
	identity := evidence.ProjectIdentity{
		EvidenceID:  "proj:" + hex.EncodeToString(idSum[:8]),
		ContentHash: hex.EncodeToString(idSum[:8]),
		Framework:   fw,
	}

	idxV3, err := AssembleEvidenceIndexV3(
		appID,
		appName,
		time.Now().UTC().Format(time.RFC3339),
		scanRes.Inventory.SourceTreeHash,
		ledger,
		identity,
		routes,
		controls,
	)
	if err != nil {
		return nil, scanRes, ThreeEvidenceSummary{}, err
	}

	summary.RuntimeVerifyQueueCount = len(idxV3.RuntimeVerifyQueue)
	return idxV3, scanRes, summary, nil
}
