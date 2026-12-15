package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/deveshctl/layerx/image"
	"github.com/deveshctl/layerx/internal/sizebudget"
	"github.com/stretchr/testify/assert"
)

func TestCompareLayerWithoutCommand(t *testing.T) {
	for _, pair := range []image.LayerDiff{
		{BeforeIndex: 0, AfterIndex: 0, AfterCommand: "COPY app /app"},
		{BeforeIndex: -1, AfterIndex: 0},
		{BeforeIndex: 0, AfterIndex: -1},
	} {
		m := compareModel{result: &image.CompareResult{LayerDiffs: []image.LayerDiff{pair}},
			theme: themeFor(""), width: 120, height: 30, keys: defaultKeys()}
		out := ansi.Strip(m.View().Content)
		assert.Contains(t, out, "Command unavailable")
		if pair.AfterCommand != "" {
			assert.Contains(t, out, pair.AfterCommand)
			assert.NotContains(t, out, "Absent")
		} else {
			assert.Equal(t, 1, strings.Count(out, "Absent"))
		}
		details, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		assert.Contains(t, ansi.Strip(details.View().Content), "#1 Command unavailable")
	}
}

func TestCompareShortWorkspaceLayerRows(t *testing.T) {
	r := &image.CompareResult{LayerDiffs: []image.LayerDiff{{}, {BeforeIndex: 1, AfterIndex: 1}}}
	m := compareModel{result: r, theme: themeFor(""), width: 80, height: 20, keys: defaultKeys()}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'G'})
	out := ansi.Strip(next.View().Content)
	assert.Contains(t, out, "#1 → #1")
	assert.Contains(t, out, "#2 → #2")
}

func TestCompareResizeBehindGuide(t *testing.T) {
	r := &image.CompareResult{}
	for i := range 20 {
		r.FileDiffs = append(r.FileDiffs, image.FileDiff{Path: fmt.Sprintf("/file-%02d", i)})
	}
	m := compareModel{result: r, theme: themeFor(""), width: 120, height: 40, keys: defaultKeys(), fileView: true}
	m.fileIndex = buildCompareFileIndex(t.Context(), r.FileDiffs, [2]image.CompareImage{})().(compareFileIndexMsg).index
	for _, msg := range []tea.Msg{tea.KeyPressMsg{Code: 'G'}, tea.KeyPressMsg{Code: '?'}, tea.WindowSizeMsg{Width: 80, Height: 20}, tea.KeyPressMsg{Code: tea.KeyEscape}} {
		next, _ := m.Update(msg)
		m = next.(compareModel)
	}
	assert.Contains(t, ansi.Strip(m.View().Content), "/file-19")
}

func TestCompareEmptyViewsOnlyOfferAvailableActions(t *testing.T) {
	m := compareModel{result: image.CompareAnalysis(&image.Analysis{}, &image.Analysis{}),
		fileIndex: &compareFileIndex{}, theme: themeFor(""), width: 110, height: 24}
	out := ansi.Strip(m.View().Content)
	assert.Contains(t, out, "No layers")
	assert.NotContains(t, out, "Enter build step")
	assert.NotContains(t, out, "Selected build step")
	m.fileView = true
	out = ansi.Strip(m.View().Content)
	assert.Contains(t, out, "No file changes")
	assert.Contains(t, out, "exact path")
	assert.NotContains(t, out, "Enter details")
}

func TestCompareCompactFileListKeepsSelectionVisible(t *testing.T) {
	r := image.CompareAnalysis(&image.Analysis{}, &image.Analysis{})
	r.FileDiffs = []image.FileDiff{{Path: "/app/one"}, {Path: "/app/two"}}
	m := compareModel{result: r, fileView: true, fileDirectory: "/app", fileFilter: "app", fileCursor: 1, theme: themeFor("")}
	m.fileIndex = buildCompareFileIndex(t.Context(), r.FileDiffs, [2]image.CompareImage{})().(compareFileIndexMsg).index
	m.rebuildFileFilter()
	for _, size := range [][2]int{{38, 8}, {48, 16}, {76, 18}, {100, 24}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = next.(compareModel)
		out := ansi.Strip(m.View().Content)
		assert.Contains(t, out, "/app/two")
		assert.NotContains(t, out, "Directory metadata is not compared.")
	}
}

func TestCompareWorkspaceSelectionAcrossResize(t *testing.T) {
	diffs := make([]image.FileDiff, 80)
	for i := range diffs {
		diffs[i] = image.FileDiff{Path: fmt.Sprintf("/app/file-%03d", i), DiffType: image.Added, AfterSize: int64(i), SizeDelta: int64(i)}
	}
	result := image.CompareAnalysis(&image.Analysis{ImageRef: "old"}, &image.Analysis{ImageRef: "new"})
	result.FileDiffs = diffs
	index := buildCompareFileIndex(t.Context(), diffs, [2]image.CompareImage{})().(compareFileIndexMsg).index
	m := compareModel{result: result, fileIndex: index, fileView: true, theme: themeFor(""), keys: defaultKeys()}
	for _, size := range [][2]int{{180, 45}, {100, 24}, {80, 20}, {140, 35}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = next.(compareModel)
		for _, key := range []rune{'G', 'k', 'g'} {
			next, _ = m.Update(tea.KeyPressMsg{Code: key})
			m = next.(compareModel)
			out := ansi.Strip(m.View().Content)
			assert.Contains(t, out, m.fileDiffAt(m.fileCursor).Path)
			assert.Len(t, strings.Split(out, "\n"), size[1])
			for _, line := range strings.Split(out, "\n") {
				assert.LessOrEqual(t, ansi.StringWidth(line), size[0])
			}
		}
	}
}

func TestCompareWorkspaceExplainsRegressionAndEscapesRefs(t *testing.T) {
	r := image.CompareAnalysis(&image.Analysis{ImageRef: "old\x1b[2J"}, &image.Analysis{ImageRef: "new\nline"})
	r.AfterEfficiency.WastedBytesDelta = 1024
	m := compareModel{overview: true, result: r, theme: themeFor(""), width: 140, height: 35}
	out := ansi.Strip(m.View().Content)
	assert.Contains(t, out, "Layer waste increased by")
	assert.Contains(t, out, "old\\x1b[2J")
	assert.Contains(t, out, "new\\nline")
	assert.NotContains(t, out, "\x1b[2J")
}

func TestCompareWorkspaceShowsMetadataAtSingleColumnWidth(t *testing.T) {
	diffs := []image.FileDiff{{Path: "/app/config", DiffType: image.Modified, ChangeReason: "uid"}}
	index := buildCompareFileIndex(t.Context(), diffs, [2]image.CompareImage{})().(compareFileIndexMsg).index
	index.before[diffs[0].Path] = &image.FileNode{UID: 41}
	index.after[diffs[0].Path] = &image.FileNode{UID: 42}
	for _, size := range [][2]int{{80, 24}, {100, 20}, {124, 32}} {
		m := compareModel{result: &image.CompareResult{FileDiffs: diffs}, fileIndex: index, fileView: true,
			theme: themeFor(""), keys: defaultKeys(), width: size[0], height: size[1]}
		assert.NotContains(t, ansi.Strip(m.View().Content), "uid:42")
		next, _ := m.Update(tea.KeyPressMsg{Code: 'm'})
		out := ansi.Strip(next.View().Content)
		assert.Contains(t, out, "uid:41", "width %d", size[0])
		assert.Contains(t, out, "uid:42", "width %d", size[0])
		assert.Contains(t, out, diffs[0].Path)
	}
}

func TestCompareKeepsEvidenceAvailableAtSplitPaneWidths(t *testing.T) {
	r := &image.CompareResult{
		Before:     image.ImageSummary{ImageRef: "/long/common/directory/for/images/old.tar", Platform: "linux/amd64"},
		After:      image.ImageSummary{ImageRef: "/long/common/directory/for/images/new.tar", Platform: "linux/arm64"},
		LayerDiffs: []image.LayerDiff{{BeforeCommand: "COPY old app", AfterCommand: "COPY new app"}},
		WasteDiffs: []image.WasteDiff{{Path: "/build/artifact", AfterWasted: 1024, WastedDelta: 1024, AfterFirstLayer: 2}},
	}
	m := compareModel{result: r, overview: true, width: 80, height: 20, theme: themeFor(""), keys: defaultKeys(),
		checks: []sizebudget.Result{{Name: "image size"}, {Name: "image growth"}}}
	press := func(code rune) string {
		next, _ := m.Update(tea.KeyPressMsg{Code: code})
		m = next.(compareModel)
		return ansi.Strip(m.View().Content)
	}
	out := ansi.Strip(m.View().Content)
	for _, value := range []string{"old.tar", "new.tar", "linux/amd64", "linux/arm64", "FAIL image size", "FAIL image growth"} {
		assert.Contains(t, out, value)
	}
	assert.Contains(t, press('c'), "FAIL image growth")
	press(tea.KeyEscape)
	m.checkError = "select the same --platform"
	m.checks = nil
	out = press('c')
	assert.Contains(t, out, "select the same --platform")
	assert.NotContains(t, out, "No size budgets configured")
	press(tea.KeyEscape)
	out = press('w')
	assert.Contains(t, out, "/build/artifact")
	assert.Contains(t, out, "After #3")
	press(tea.KeyEscape)
	press('1')
	out = press(tea.KeyEnter)
	assert.Contains(t, out, "COPY old app")
	assert.Contains(t, out, "COPY new app")
}
