package app

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"
	"vanguard/internal/autopaste"
	"vanguard/internal/bitwarden"
	"vanguard/internal/launcher"
	"vanguard/internal/vault"

	// The catalogs of the app's messages, registered with package i18n:
	// their languages become the app's.
	_ "vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// user is the person the vault is open for, as the window shows them.
type user struct {
	Name  string
	Email string
}

// app is the vault the window shows, in signals: the elements that show
// them change as they do. Its view is in app_view.go, its field rows in
// detail_rows.go, and its dialogs in editor.go.
type app struct {
	vault *ui.Signal[vault.Vault]
	user  user

	// screen is which screen the window shows: the log-in form, the
	// sign-up form, or the vault. account is the session's account: the
	// master password the unlock form asks for, which signing out
	// forgets. savedEmail is what the log-in form's "remember my email"
	// keeps, and rememberEmail whether it is kept.
	screen        *ui.Signal[authScreen]
	account       account
	savedEmail    string
	rememberEmail bool
	// server is the server address the log-in and sign-up forms start
	// with, kept from the last one used; empty means defaultServer.
	server string
	// transport are the server's connection options: extra headers a
	// reverse proxy in front of it asks for, and a private CA it signs
	// with. serverTransports keeps options keyed by normalized server URL so
	// multiple servers can each have their own headers/CA.
	transport        bitwarden.TransportOptions
	serverTransports map[string]bitwarden.TransportOptions
	transportOpen    *ui.Signal[bool]
	// transportRev is bumped when the options change, so the Preferences
	// row's summary redraws.
	transportRev *ui.Signal[int]

	// Multi-account state: slots holds every signed-in account with its own
	// session, decrypted vault, lock state, push socket, and unlock envelopes.
	// fallbackSlot adapts slotless unit tests (which set a.session / a.vault
	// directly) onto the same slot machinery without duplicating logic.
	slots               []*accountSlot
	fallbackSlot        *accountSlot
	accountsRev         *ui.Signal[int]
	activeAccountID     *ui.Signal[string]
	mergedAccounts      *ui.Signal[bool]
	addAccountOpen      *ui.Signal[bool]
	addAccountContinue  *ui.Signal[bool]
	addAccountAdded     *ui.Signal[[]string]
	collapsedAccounts   *ui.Set[string]
	globalAccountFilter *ui.Set[string]
	globalGrouped       *ui.Signal[bool]
	globalItems         *ui.Memo[[]globalSearchItem]
	selectedAccount     *ui.Signal[string]
	targetAccountID     *ui.Signal[string]
	launcherVault       *ui.Signal[vault.Vault]

	// Embedded domain state structs — each owns its signals, init, and reset
	// methods in its respective file.
	accountManageState
	orgAdminState
	sendsState
	generatorUIState
	portabilityState
	twoFactorState
	newDeviceState
	deviceLoginState
	ssoState
	authApprovalState
	prefsState
	sshAgentRuntime
	passkeyAutoFillRuntime
	watchtowerState
	biometricState
	pinState

	// vaultFilter, scope, folder, collection and kind are the filter: the
	// vault switcher (all, personal, or an organization), the rail scope,
	// personal folder, shared collection, and item type.
	vaultFilter   *ui.Signal[string]
	vaultMenuOpen *ui.Signal[bool]
	scope         *ui.Signal[vault.Scope]
	folder        *ui.Signal[string]
	collection    *ui.Signal[string]
	kind          *ui.Signal[vault.CipherType]

	// query filters within the list; globalQuery looks through the whole
	// vault, whatever the filter is.
	query            *ui.Signal[string]
	listSearchOpen   *ui.Signal[bool]
	categoryMenuOpen *ui.Signal[bool]
	sortBy           *ui.Signal[vault.SortBy]
	sortMenuOpen     *ui.Signal[bool]
	globalQuery      *ui.Signal[string]
	// globalOpen shows the global search as the field in place of the
	// button that opens it; globalResults are the ciphers it found, shown
	// in a panel under the field, globalCursor the one ↑ and ↓ chose.
	globalOpen    *ui.Signal[bool]
	globalResults *ui.Memo[[]vault.Cipher]
	globalCursor  *ui.Signal[int]
	// userMenuOpen shows the user's menu under their chip.
	userMenuOpen *ui.Signal[bool]

	// selected is the chosen cipher's ID; selectedMany holds multi-selection.
	selected       *ui.Signal[string]
	selectedMany   *ui.Set[string]
	shown          *ui.Memo[[]vault.Cipher]
	chosenCipher   *ui.Memo[vault.Cipher]
	dragOverTarget *ui.Signal[string]

	// expanded holds the folders whose subfolders show in the rail's tree;
	// collapsedOrgs tracks organizations collapsed in the rail (expanded by
	// default); expandedCols tracks nested collections expanded in the rail.
	expanded      *ui.Set[string]
	collapsedOrgs *ui.Set[string]
	expandedCols  *ui.Set[string]

	// locked says whether the vault asks for the master password. The menu
	// says so, and Lock and Sign out change it.
	locked *ui.Signal[bool]

	// revealed keeps whether a secret shows, by what it is and whose: a
	// password hidden again as the choice moves away.
	revealed map[string]*ui.Signal[bool]

	// The split dividers' widths, in DIPs.
	railWidth *ui.Signal[float32]
	listWidth *ui.Signal[float32]

	// The dialogs: newOpen shows the new-item dialog (optionally pre-filled
	// from newSeed when cloning); editing holds the cipher being edited;
	// folderDialog holds the folder being added or renamed; repromptReq asks
	// for the master password before protected actions; historyCipher shows a
	// login's password history.
	newOpen          *ui.Signal[bool]
	newSeed          *vault.Cipher
	editing          *ui.Signal[*vault.Cipher]
	folderDialog     *ui.Signal[*folderRequest]
	assignDialog     *ui.Signal[*vault.Cipher]
	shareDialog      *ui.Signal[*shareRequest]
	collectionDialog *ui.Signal[*collectionRequest]
	repromptReq      *ui.Signal[*repromptRequest]
	historyCipher    *ui.Signal[*vault.Cipher]
	passkeyDialog    *ui.Signal[*passkeyDialogRequest]
	// confirmOpen asks about an irreversible action, whose title and
	// message are confirmTitle and confirmMessage and whose action is
	// confirmDo.
	confirmOpen    *ui.Signal[bool]
	confirmTitle   *ui.Signal[string]
	confirmMessage *ui.Signal[string]
	confirmDo      func()

	// In-memory attachment binaries for local/test vaults without a remote server.
	localAttachmentsMu sync.Mutex
	localAttachments   map[string][]byte

	// Website icons cache (memory + hashed disk cache) and revision signal for
	// reactive tile updates across the main window and Quick Access.
	websiteIcons    *websiteIconManager
	websiteIconsRev *ui.Signal[int]
	iconFetchFn     func(ctx context.Context, host string) ([]byte, error)

	// session is the connection to the Vaultwarden server: its keys and
	// client. nil while the app runs on the seeded local vault (the
	// tests) or after signing out.
	session *bitwarden.Session
	// ctxP is the window's context, taken when the view is made, so a
	// goroutine can post its results back; nil in tests without a window.
	// An atomic pointer: the view sets it on the UI thread while a
	// goroutine may be reading it to post.
	ctxP atomic.Pointer[ui.Context]

	// syncingSig, syncStatus and pushConnected mirror the active slot's live
	// sync/push status for the top bar.
	syncingSig    *ui.Signal[bool]
	syncStatus    *ui.Signal[string]
	pushConnected *ui.Signal[bool]

	// loggingIn is true while the log-in or sign-up form waits on the
	// server; unlocking is true while the unlock form derives keys and
	// decrypts the local cache; authErr is the message under the form when
	// it failed.
	loggingIn *ui.Signal[bool]
	unlocking *ui.Signal[bool]
	authErr   *ui.Signal[string]
	// ctxReady closes when the main view first installs its ui.Context, so
	// a startup deep link can wait for the window before posting to it.
	ctxReady chan struct{}
	ctxOnce  sync.Once
	// online makes the auth forms log in on a server. It is set by main
	// when the real app runs; the tests leave it off, on the seeded
	// in-memory vault, so the views work without a network.
	online bool
	// toastFn, when set by a test, receives each toast instead of the
	// window showing it.
	toastFn func(title, description, kind string)
	// openURLFn, when set by a test, receives each browser URL instead of
	// opening the system browser. openURLErrFn lets tests simulate a browser
	// launch failure (for example on headless or misconfigured systems).
	openURLFn    func(url string)
	openURLErrFn func(url string) error

	// store persists the account metadata, user-key-sealed tokens, and
	// encrypted vault cache across restarts; nil in headless tests unless
	// explicitly configured.
	store        *persistStore
	deviceID     string
	lastSyncedAt time.Time

	// Auto-paste state for Quick Access (macOS Accessibility permission tracking).
	paster         autopaste.Paster
	pasteNeedsPerm *ui.Signal[bool]
	pasteHasPerm   *ui.Signal[bool]

	// Security monitors and smart clipboard auto-clear state.
	stopMonitors      func()
	clipMu            sync.Mutex
	clipTimer         *time.Timer
	clipGen           uint64
	clipDelayOverride time.Duration
	readClipboardFn   func() string
	clearClipboardFn  func()
	setThemeFn        func(mygo.ThemeSource)
	setOpenAtLoginFn  func(bool) error
	setShortcutFn     func(bool, string) error
	// checkUpdatesFn overrides the updater check in tests; nil calls the
	// updater plugin.
	checkUpdatesFn func()

	tray     *mygo.Tray
	win      *mygo.Window
	prefsWin *mygo.Window
	quick    *launcher.Launcher
	quitting bool

	// updateItem is the "Check for Updates…" item of the app menu, whose
	// label relabelUpdateItem keeps in the language the app shows.
	updateItem     *mygo.MenuItem
	fileMenu       *mygo.MenuItem
	fileNewItem    *mygo.MenuItem
	fileImportItem *mygo.MenuItem
	fileExportItem *mygo.MenuItem
	fileCloseItem  *mygo.MenuItem
}

func newApp() *app {
	a := &app{
		vault:            ui.NewSignalFunc(vault.SeededVault(), sameVault),
		user:             user{Name: "Avery", Email: "avery@example.com"},
		screen:           ui.NewSignal(screenLogin),
		vaultFilter:      ui.NewSignal(""),
		vaultMenuOpen:    ui.NewSignal(false),
		scope:            ui.NewSignal(vault.ScopeAll),
		folder:           ui.NewSignal(""),
		collection:       ui.NewSignal(""),
		kind:             ui.NewSignal[vault.CipherType](0),
		query:            ui.NewSignal(""),
		listSearchOpen:   ui.NewSignal(false),
		categoryMenuOpen: ui.NewSignal(false),
		sortBy:           ui.NewSignal(vault.SortDefault),
		sortMenuOpen:     ui.NewSignal(false),
		selected:         ui.NewSignal(""),
		selectedMany:     ui.NewSet[string](),
		dragOverTarget:   ui.NewSignal(""),

		globalQuery:  ui.NewSignal(""),
		globalOpen:   ui.NewSignal(false),
		globalCursor: ui.NewSignal(0),
		userMenuOpen: ui.NewSignal(false),
		locked:       ui.NewSignal(false),

		newOpen:          ui.NewSignal(false),
		editing:          ui.NewSignal[*vault.Cipher](nil),
		folderDialog:     ui.NewSignal[*folderRequest](nil),
		assignDialog:     ui.NewSignal[*vault.Cipher](nil),
		shareDialog:      ui.NewSignal[*shareRequest](nil),
		collectionDialog: ui.NewSignal[*collectionRequest](nil),
		repromptReq:      ui.NewSignal[*repromptRequest](nil),
		historyCipher:    ui.NewSignal[*vault.Cipher](nil),
		passkeyDialog:    ui.NewSignal[*passkeyDialogRequest](nil),
		confirmOpen:      ui.NewSignal(false),
		confirmTitle:     ui.NewSignal(""),
		confirmMessage:   ui.NewSignal(""),

		transportOpen:    ui.NewSignal(false),
		transportRev:     ui.NewSignal(0),
		serverTransports: map[string]bitwarden.TransportOptions{},

		accountsRev:         ui.NewSignal(0),
		activeAccountID:     ui.NewSignal(""),
		mergedAccounts:      ui.NewSignal(false),
		addAccountOpen:      ui.NewSignal(false),
		addAccountContinue:  ui.NewSignal(false),
		addAccountAdded:     ui.NewSignalFunc[[]string](nil, sameStringSlice),
		collapsedAccounts:   ui.NewSet[string](),
		globalAccountFilter: ui.NewSet[string](),
		globalGrouped:       ui.NewSignal(false),
		selectedAccount:     ui.NewSignal(""),
		targetAccountID:     ui.NewSignal(""),
		launcherVault:       ui.NewSignalFunc(vault.SeededVault(), sameVault),

		revealed:      map[string]*ui.Signal[bool]{},
		expanded:      ui.NewSet[string](),
		collapsedOrgs: ui.NewSet[string](),
		expandedCols:  ui.NewSet[string](),
		railWidth:     ui.NewSignal[float32](196),
		listWidth:     ui.NewSignal[float32](266),

		syncingSig:    ui.NewSignal(false),
		syncStatus:    ui.NewSignal(""),
		pushConnected: ui.NewSignal(false),
		loggingIn:     ui.NewSignal(false),
		unlocking:     ui.NewSignal(false),
		authErr:       ui.NewSignal(""),
		ctxReady:      make(chan struct{}),

		pasteNeedsPerm: ui.NewSignal(false),
		pasteHasPerm:   ui.NewSignal(false),

		websiteIconsRev: ui.NewSignal(0),
	}
	a.websiteIcons = newWebsiteIconManager(func() string {
		if a.store == nil {
			return ""
		}
		return a.store.iconCacheDir()
	}, func() {
		a.post(a.bumpWebsiteIconsRev)
	})
	a.accountManageState.init()
	a.orgAdminState.init()
	a.sendsState.init()
	a.generatorUIState.init()
	a.portabilityState.init()
	a.twoFactorState.init()
	a.newDeviceState.init()
	a.deviceLoginState.init()
	a.ssoState.init()
	a.authApprovalState.init()
	a.prefsState.init()
	a.sshAgentRuntime.init()
	a.passkeyAutoFillRuntime.init()
	a.watchtowerState.init()
	a.biometricState.init()
	a.pinState.init()
	a.fallbackSlot = &accountSlot{
		LegacyRoot:          true,
		Vault:               a.vault,
		Locked:              a.locked,
		SyncingSig:          a.syncingSig,
		SyncStatus:          a.syncStatus,
		PushConnected:       a.pushConnected,
		BioCanUnlock:        a.bioCanUnlock,
		BioModeSig:          a.bioModeSig,
		PINCanUnlock:        a.pinCanUnlock,
		PINModeSig:          a.pinModeSig,
		PendingAuthRequests: ui.NewSignalFunc[[]bitwarden.AuthRequest](nil, sameAuthRequests),
		DeviceTrusted:       ui.NewSignal(false),
	}
	a.shown = ui.NewMemoFunc(func() []vault.Cipher {
		v := a.displayVault()
		// The global search narrows the list too, so typing in the bar
		// shows what it found without the filter changing.
		if q := a.globalQuery.Get(); q != "" {
			items := a.globalItems.Get()
			out := make([]vault.Cipher, len(items))
			for i, it := range items {
				out[i] = it.Cipher
			}
			return out
		}
		return v.Matching(vault.Filter{
			Vault:      a.vaultFilter.Get(),
			Scope:      a.scope.Get(),
			Folder:     a.folder.Get(),
			Collection: a.collection.Get(),
			Type:       a.kind.Get(),
			Query:      a.query.Get(),
			Sort:       a.sortBy.Get(),
		})
	}, sameCiphers)

	a.chosenCipher = ui.NewMemoFunc(func() vault.Cipher {
		v := a.displayVault()
		if a.selectedMany != nil && a.selectedMany.Len() == 1 {
			if vals := a.selectedMany.Keys(); len(vals) == 1 {
				return v.ByID(vals[0])
			}
		}
		return v.ByID(a.selected.Get())
	}, sameCipherValue)

	a.globalItems = ui.NewMemoFunc(func() []globalSearchItem {
		return a.globalSearchMatched()
	}, sameGlobalSearchItems)

	a.globalResults = ui.NewMemoFunc(func() []vault.Cipher {
		items := a.globalItems.Get()
		if len(items) == 0 {
			return nil
		}
		out := make([]vault.Cipher, len(items))
		for i, it := range items {
			out[i] = it.Cipher
		}
		return out
	}, sameCiphers)

	a.shownSends = ui.NewMemoFunc(func() []vault.Send {
		return a.displayVault().MatchingSends(vault.SendFilter{
			Type:   a.sendTypeFilter.Get(),
			Status: a.sendStatusFilter.Get(),
			Query:  a.sendQuery.Get(),
			Sort:   a.sendSortBy.Get(),
		})
	}, sameSends)

	a.chosenSend = ui.NewMemoFunc(func() vault.Send {
		return a.displayVault().SendByID(a.selectedSend.Get())
	}, sameSendValue)

	a.wtReports = ui.NewMemoFunc(a.computeWatchtowerReports, sameWTAccountReports)

	return a
}

func (a *app) inSendScope() bool {
	return a.scope.Get() == vault.ScopeSend && a.folder.Get() == "" && a.collection.Get() == ""
}

func sameVault(x, y vault.Vault) bool        { return vault.SameVault(x, y) }
func sameSends(x, y []vault.Send) bool       { return vault.SameSends(x, y) }
func sameSendValue(x, y vault.Send) bool     { return vault.SameSend(x, y) }
func sameCiphers(x, y []vault.Cipher) bool   { return vault.SameCiphers(x, y) }
func sameCipherValue(x, y vault.Cipher) bool { return vault.SameCipher(x, y) }

func sameStringSlice(x, y []string) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// reveal returns the signal that says whether a secret shows, making it the
// first time the secret is opened. The key is what the secret is and whose,
// so two ciphers' passwords are two signals.
func (a *app) reveal(key string) *ui.Signal[bool] {
	sig, ok := a.revealed[key]
	if !ok {
		sig = ui.NewSignal(false)
		a.revealed[key] = sig
	}
	return sig
}

// copyText puts text on the clipboard and schedules automatic clearing per
// the user's clipboard preference. It is the plain copy: a secret goes
// through copySecretText so clipboard history tools skip it.
func (a *app) copyText(text string) {
	a.copyTextAs(text, false)
}

// copySecretText copies a secret (a password, one-time code, card number,
// private key, hidden field, or a whole note that can hold one) and marks
// the write concealed, so clipboard managers leave it out of their history.
func (a *app) copySecretText(text string) {
	a.copyTextAs(text, true)
}

func (a *app) copyTextAs(text string, concealed bool) {
	clipboardWrite(a.windowCtx(), text, concealed)
	a.scheduleClipboardClear(text)
}

// openURL opens a page in the default browser. It can be replaced in tests;
// the URL itself is not logged because Duo and WebAuthn entry URLs carry
// one-time request material.
var openURL = func(url string) {
	if err := mygo.Shell.OpenExternal(url); err != nil {
		log.Printf("opening browser link: %v", err)
	}
}

// openExternalURL opens a page in the system browser, through the test
// hook when one is installed.
func (a *app) openExternalURL(url string) {
	_ = a.openExternalURLWithErr(url)
}

// openExternalURLWithErr opens a page in the system browser and reports any
// launch failure without logging the URL (SSO/Duo/WebAuthn URLs carry one-time
// request material).
func (a *app) openExternalURLWithErr(raw string) error {
	if a.openURLErrFn != nil {
		return a.openURLErrFn(raw)
	}
	if a.openURLFn != nil {
		a.openURLFn(raw)
		return nil
	}
	if err := mygo.Shell.OpenExternal(raw); err != nil {
		log.Printf("opening browser link: %v", err)
		return err
	}
	return nil
}
