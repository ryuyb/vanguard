package app

import (
	"errors"
	"fmt"
	"math"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// generatorUIState holds the main-window generator page, editor history modal,
// and per-account encrypted generator history.
type generatorUIState struct {
	generatorOpen            *ui.Signal[bool]
	generatorHistoryOpen     *ui.Signal[bool]
	generatorHistoryModal    *ui.Signal[*generatorHistoryModalRequest]
	generatorMain            *generatorState
	generatorHistory         []generatorHistoryEntry
	generatorHistoryRev      *ui.Signal[int]
	generatorHistoryReadOnly bool
	generatorRevealed        *ui.Set[string]
}

func (s *generatorUIState) init() {
	s.generatorOpen = ui.NewSignal(false)
	s.generatorHistoryOpen = ui.NewSignal(false)
	s.generatorHistoryModal = ui.NewSignal[*generatorHistoryModalRequest](nil)
	s.generatorMain = newGeneratorState(20)
	s.generatorHistoryRev = ui.NewSignal(0)
	s.generatorRevealed = ui.NewSet[string]()
}

func (s *generatorUIState) closeTransientOnLock() {
	if s.generatorHistoryModal != nil {
		s.generatorHistoryModal.Set(nil)
	}
	if s.generatorHistoryOpen != nil {
		s.generatorHistoryOpen.Set(false)
	}
	if s.generatorRevealed != nil {
		s.generatorRevealed.Clear()
	}
}

// generatorState is the option and result state of one generator surface:
// the main-window standalone page, Create Login, or Create Send. Each surface
// owns its own signals; history is shared through the app.
type generatorState struct {
	defaultLength int

	algorithm      *ui.Signal[string]
	length         *ui.Signal[float64]
	lower          *ui.Signal[bool]
	upper          *ui.Signal[bool]
	digits         *ui.Signal[bool]
	symbols        *ui.Signal[bool]
	avoidAmbiguous *ui.Signal[bool]
	words          *ui.Signal[float64]
	separator      *ui.Signal[string]
	capitalize     *ui.Signal[bool]
	number         *ui.Signal[bool]
	optionsOpen    *ui.Signal[bool]

	current   *ui.Signal[crypto.GeneratedPassword]
	draftID   *ui.Signal[string]
	currentID *ui.Signal[string]
	revealed  *ui.Signal[bool]

	// syncedConfig is the configuration string of the generated current
	// value; option watchers ignore the initial observation and only
	// regenerate when it differs.
	syncedConfig string
}

func newGeneratorState(defaultLength int) *generatorState {
	return &generatorState{
		defaultLength:  defaultLength,
		algorithm:      ui.NewSignal(crypto.GeneratorAlgorithmRandom),
		length:         ui.NewSignal(float64(defaultLength)),
		lower:          ui.NewSignal(true),
		upper:          ui.NewSignal(true),
		digits:         ui.NewSignal(true),
		symbols:        ui.NewSignal(true),
		avoidAmbiguous: ui.NewSignal(true),
		words:          ui.NewSignal(float64(crypto.GeneratorDefaultWords)),
		separator:      ui.NewSignal("-"),
		capitalize:     ui.NewSignal(true),
		number:         ui.NewSignal(false),
		optionsOpen:    ui.NewSignal(true),
		current:        ui.NewSignal(crypto.GeneratedPassword{}),
		draftID:        ui.NewSignal(""),
		currentID:      ui.NewSignal(""),
		revealed:       ui.NewSignal(true),
	}
}

func (g *generatorState) configPeek() crypto.GeneratorConfig {
	return crypto.GeneratorConfig{
		Algorithm:      g.algorithm.Peek(),
		Length:         int(math.Round(g.length.Peek())),
		Lower:          g.lower.Peek(),
		Upper:          g.upper.Peek(),
		Digits:         g.digits.Peek(),
		Symbols:        g.symbols.Peek(),
		AvoidAmbiguous: g.avoidAmbiguous.Peek(),
		Words:          int(math.Round(g.words.Peek())),
		Separator:      g.separator.Peek(),
		Capitalize:     g.capitalize.Peek(),
		Number:         g.number.Peek(),
	}
}

// configKeyTracked reads the option signals reactively and formats a key
// representing the full configuration.
func (g *generatorState) configKeyTracked() string {
	return fmt.Sprintf("%s|%d|%t%t%t%t|%t|%d|%s|%t|%t",
		g.algorithm.Get(),
		int(math.Round(g.length.Get())),
		g.lower.Get(), g.upper.Get(), g.digits.Get(), g.symbols.Get(),
		g.avoidAmbiguous.Get(),
		int(math.Round(g.words.Get())),
		g.separator.Get(),
		g.capitalize.Get(),
		g.number.Get(),
	)
}

func (g *generatorState) configKeyPeek() string {
	c := g.configPeek()
	return fmt.Sprintf("%s|%d|%t%t%t%t|%t|%d|%s|%t|%t",
		c.Algorithm, c.Length, c.Lower, c.Upper, c.Digits, c.Symbols,
		c.AvoidAmbiguous, c.Words, c.Separator, c.Capitalize, c.Number,
	)
}

func (g *generatorState) resetDefaults() {
	g.algorithm.Set(crypto.GeneratorAlgorithmRandom)
	g.length.Set(float64(g.defaultLength))
	g.lower.Set(true)
	g.upper.Set(true)
	g.digits.Set(true)
	g.symbols.Set(true)
	g.avoidAmbiguous.Set(true)
	g.words.Set(float64(crypto.GeneratorDefaultWords))
	g.separator.Set("-")
	g.capitalize.Set(true)
	g.number.Set(false)
}

// clearCurrent drops generated plaintext and history references on lock.
func (g *generatorState) clearCurrent() {
	g.current.Set(crypto.GeneratedPassword{})
	g.draftID.Set("")
	g.currentID.Set("")
	g.syncedConfig = ""
}

// generateState generates a password from g's options and records it in the
// shared history. An explicit generation (button click / shortcut) always
// adds a new history entry; an option adjustment replaces the in-progress
// draft entry so tuning options does not flood the history.
func (a *app) generateState(g *generatorState, explicit bool) (crypto.GeneratedPassword, bool) {
	res, err := crypto.GeneratePassword(g.configPeek())
	if err != nil {
		if errors.Is(err, crypto.ErrGeneratorNoCharset) {
			a.toast(locales.GeneratorNeedCharsetToast(), "", "error")
		} else {
			a.toast(locales.GeneratorGenerateFailedToast(), "", "error")
		}
		return crypto.GeneratedPassword{}, false
	}
	replaceID := ""
	if !explicit {
		replaceID = g.draftID.Peek()
	}
	id := a.generatorHistoryInsert(res, replaceID)
	g.draftID.Set(id)
	g.currentID.Set(id)
	g.current.Set(res)
	g.revealed.Set(true)
	g.syncedConfig = g.configKeyPeek()
	return res, true
}

// generateIntoEditor generates and fills a password field, recording the
// result in history.
func (a *app) generateIntoEditor(g *generatorState, pw *ui.Signal[string], show *ui.Signal[bool]) bool {
	res, ok := a.generateState(g, true)
	if !ok {
		return false
	}
	if pw != nil {
		pw.Set(res.Value)
	}
	if show != nil {
		show.Set(true)
	}
	return true
}

func (a *app) regenerateGenerator(g *generatorState) {
	if _, ok := a.generateState(g, true); ok {
		a.toast(locales.GeneratorHistoryRegeneratedToast(), "", "success")
	}
}

func (a *app) toggleMainGeneratorHistory() {
	if a.generatorHistoryOpen.Peek() {
		a.generatorHistoryOpen.Set(false)
		a.generatorRevealed.Clear()
		return
	}
	a.generatorRevealed.Clear()
	a.generatorHistoryOpen.Set(true)
}

// openGeneratorPage shows the standalone generator page in the main window,
// keeping the current vault filters/selection so leaving restores them.
func (a *app) openGeneratorPage() {
	if a.locked.Peek() {
		return
	}
	a.leaveWatchtower()
	a.generatorOpen.Set(true)
	a.generatorHistoryOpen.Set(false)
	a.generatorRevealed.Clear()
	g := a.generatorMain
	if g.current.Peek().Value == "" {
		a.generateState(g, false)
	}
}

func (a *app) closeGeneratorPage() {
	if a.generatorOpen != nil && a.generatorOpen.Peek() {
		a.generatorOpen.Set(false)
	}
	if a.generatorHistoryOpen != nil && a.generatorHistoryOpen.Peek() {
		a.generatorHistoryOpen.Set(false)
	}
	if a.generatorRevealed != nil {
		a.generatorRevealed.Clear()
	}
}

func (a *app) openNewLoginWithGeneratorPassword() {
	value := a.generatorMain.current.Peek().Value
	if value == "" {
		return
	}
	seed := vault.Cipher{Type: vault.TypeLogin, Login: &vault.Login{Password: value}}
	a.newItem()
	a.newSeed = &seed
}

func (a *app) openNewSendWithGeneratorPassword() {
	value := a.generatorMain.current.Peek().Value
	if value == "" {
		return
	}
	a.sendEditorReq.Set(&sendEditorRequest{
		Editing:         false,
		InitialPassword: value,
		Send: vault.Send{
			Type:         vault.SendTypeText,
			DeletionDate: time.Now().UTC().Add(7 * 24 * time.Hour),
			Text:         &vault.SendText{Hidden: false},
		},
	})
}
