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
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	output := &cancelOutput{cancel: cancel, title: title}
	p := tea.NewProgram(pickerModel{title: title}, tea.WithInput(nil), tea.WithOutput(output), tea.WithWindowSize(80, 24), tea.WithContext(ctx))
	_, err := p.Run()
	if !errors.Is(err, tea.ErrProgramKilled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("initial view did not render before cancellation deadline: %v", ctx.Err())
	}
	got := output.String()
	enter := strings.Index(got, "\x1b[?1049h")
	frame := strings.Index(got, title)
	leave := strings.Index(got, "\x1b[?1049l")
	if enter < 0 || frame <= enter || leave <= frame {
		t.Fatalf("expected initial view between alternate-screen enter and exit: %q", got)
	}
}

type cancelOutput struct {
	strings.Builder
	cancel context.CancelFunc
	title  string
}

func (w *cancelOutput) Write(p []byte) (int, error) {
	n, err := w.Builder.Write(p)
	if strings.Contains(w.String(), w.title) {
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
