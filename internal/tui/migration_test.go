// ---
// relationships:
//
//	verifies: DESIGN
//
// ---
package tui

import (
	"context"
	"errors"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/wyrd-company/gitpr/internal/model"
)

func TestV2ViewsAlwaysUseAlternateScreen(t *testing.T) {
	for _, m := range []tea.Model{&Model{}, &Model{width: 80, height: 24}, pickerModel{title: "Choose a PR"}} {
		if v := m.View(); !v.AltScreen || v.Content == "" {
			t.Fatalf("%T loses initial/empty view: %#v", m, v)
		}
	}
}

func TestPickerPressSelectCancelAndRelease(t *testing.T) {
	prs := []model.PR2{{ID: "first"}, {ID: "second"}}
	m := pickerModel{prs: prs}
	next, cmd := m.Update(tea.KeyReleaseMsg{Code: 'j'})
	if cmd != nil || next.(pickerModel).cursor != 0 {
		t.Fatal("release must not navigate")
	}
	// Terminals that report a base code can send Dvorak's j from the QWERTY c position.
	dvorakJ := tea.KeyPressMsg{Code: 'j', BaseCode: 'c', Text: "j"}
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyUp}, dvorakJ} {
		next, _ = m.Update(key)
		m = next.(pickerModel)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if next.(pickerModel).selected != "second" || cmd == nil {
		t.Fatal("selection failed")
	}
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, testKey("q"), {Code: 'c', Mod: tea.ModCtrl}} {
		next, cmd = m.Update(key)
		if !next.(pickerModel).canceled || cmd == nil {
			t.Fatal("cancel failed")
		}
	}
}

func TestV2BackgroundResponsesAreModelLocal(t *testing.T) {
	dark, light := &Model{}, pickerModel{}
	dark.Update(tea.BackgroundColorMsg{Color: color.RGBA{A: 255}})
	next, _ := light.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 255, G: 255, B: 255, A: 255}})
	light = next.(pickerModel)
	for _, tc := range []struct{ got, want string }{
		{dark.palette().titleStyle.Render("Example"), "106;165;255"},
		{light.palette().titleStyle.Render("Example"), "11;79;168"},
	} {
		if !strings.Contains(tc.got, tc.want) {
			t.Fatalf("background response: %q", tc.got)
		}
	}
}

func TestSpacePressPagesDiff(t *testing.T) {
	report := constructedReview()
	m := &Model{width: 80, height: 8, screen: diffScreen, review: &report}
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if m.diffOffset == 0 {
		t.Fatal("space did not page")
	}
}

// The picker must paint its initial view and leave the alternate screen when canceled.
func TestPickerProgramRendersAndRestoresScreenOnCancellation(t *testing.T) {
	const title = "Choose a PR"
	got := renderInitialFrame(t, pickerModel{title: title}, title)
	enter := strings.Index(got, "\x1b[?1049h")
	frame := strings.Index(got, title)
	leave := strings.Index(got, "\x1b[?1049l")
	if enter < 0 || frame <= enter || leave <= frame {
		t.Fatalf("expected initial view between alternate-screen enter and exit: %q", got)
	}
}

func TestProgramRendersAfterMalformedPRTitle(t *testing.T) {
	const incompleteOSC = "\x1b]0;\xe6\x9c"
	const followingRow = "Following record"
	const titleTail = "rest of the title"
	records := []model.PR2{
		{ID: "first", Title: "First record", State: model.PRStateOpen},
		{ID: "second", Title: "Malformed title " + incompleteOSC, State: model.PRStateOpen},
		{ID: "third", Title: followingRow, State: model.PRStateOpen},
	}
	detail := records[1]
	detail.Title += titleTail
	for _, tc := range []struct {
		name string
		view tea.Model
		want string
	}{
		{"list", loadedProgramModel{&Model{screen: listScreen, openRecords: records}}, followingRow},
		{"detail", loadedProgramModel{&Model{screen: detailScreen, currentPR: &detail}}, titleTail},
		{"picker", pickerModel{title: "Choose a PR", prs: records}, followingRow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			renderInitialFrame(t, tc.view, tc.want)
		})
	}
}

type loadedProgramModel struct{ *Model }

// Use the supplied model state without running the startup command that loads PRs.
func (loadedProgramModel) Init() tea.Cmd { return nil }

func renderInitialFrame(t *testing.T, m tea.Model, want string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	output := &cancelOutput{cancel: cancel, match: want}
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(output), tea.WithWindowSize(80, 24), tea.WithContext(ctx))
	if _, err := p.Run(); !errors.Is(err, tea.ErrProgramKilled) || ctx.Err() != context.Canceled {
		t.Fatalf("initial view did not render %q before cancellation: %v, %v; output %q", want, err, ctx.Err(), output.String())
	}
	return output.String()
}

type cancelOutput struct {
	strings.Builder
	cancel context.CancelFunc
	match  string
}

func (w *cancelOutput) Write(p []byte) (int, error) {
	n, err := w.Builder.Write(p)
	if strings.Contains(w.String(), w.match) {
		w.cancel()
	}
	return n, err
}

func TestListOnlyNavigatesOnPress(t *testing.T) {
	m := &Model{openRecords: []model.PR2{{ID: "first"}, {ID: "second"}}}
	m.Update(tea.KeyReleaseMsg{Code: 'j'})
	if m.listCursor != 0 {
		t.Fatal("release navigated list")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.listCursor != 1 {
		t.Fatal("down did not navigate")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.listCursor != 0 {
		t.Fatal("up did not navigate")
	}
	for _, key := range []tea.KeyPressMsg{testKey("q"), {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := m.Update(key)
		if cmd == nil {
			t.Fatal("quit ignored")
		}
	}
}
