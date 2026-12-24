package app

import (
	"context"
	"log"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
	"vanguard/internal/autopaste"
	"vanguard/internal/biounlock"
	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/security"
	"vanguard/internal/sshagent"
	"vanguard/internal/vault"

	"vanguard/internal/launcher"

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
	slots               []*accountSlot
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

	// Account management (Preferences > Account > account detail and its
	// centered dialogs). Sensitive inputs live here, not in view-local
	// closures, so lock, dialog close and quit clear them reliably.
	accountDetailID     *ui.Signal[string]
	accountNotice       *ui.Signal[string]
	accountDialogOpen   *ui.Signal[bool]
	accountDialogKind   *ui.Signal[string]
	accountDialogSlot   *ui.Signal[string]
	accountBusy         *ui.Signal[bool]
	accountErr          *ui.Signal[string]
	accountDeleteStep   *ui.Signal[int]
	accountEmailStep    *ui.Signal[int]
	accountEmailSent    *ui.Signal[string]
	acctCurrentPw       *ui.Signal[string]
	acctNewPw           *ui.Signal[string]
	acctConfirmPw       *ui.Signal[string]
	acctShowCurrent     *ui.Signal[bool]
	acctShowNew         *ui.Signal[bool]
	acctShowConfirm     *ui.Signal[bool]
	acctCurrentPwErr    *ui.Signal[string]
	acctNewPwErr        *ui.Signal[string]
	acctConfirmPwErr    *ui.Signal[string]
	acctNewEmail        *ui.Signal[string]
	acctConfirmEmail    *ui.Signal[string]
	acctNewEmailErr     *ui.Signal[string]
	acctConfirmEmailErr *ui.Signal[string]
	acctEmailCode       *ui.Signal[string]
	acctEmailCodeErr    *ui.Signal[string]
	acctDeleteEmail     *ui.Signal[string]
	acctDeleteEmailErr  *ui.Signal[string]
	acctKDFType         *ui.Signal[int]
	acctKDFIterations   *ui.Signal[string]
	acctArgonMemory     *ui.Signal[string]
	acctArgonIters      *ui.Signal[string]
	acctArgonParallel   *ui.Signal[string]
	acctKDFErr          *ui.Signal[string]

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

	// Organization management backend view: open says whether the vault view
	// shows the management pages instead of the three columns; orgAdminOrgID
	// is the managed organization and orgAdminPage the active page. Loading,
	// error, forbidden, and data are signals so the view stays write-free.
	orgAdminOpen            *ui.Signal[bool]
	orgAdminOrgID           *ui.Signal[string]
	orgAdminPage            *ui.Signal[orgAdminPage]
	orgAdminLoading         *ui.Signal[bool]
	orgAdminErr             *ui.Signal[string]
	orgAdminForbidden       *ui.Signal[bool]
	orgAdminData            *ui.Signal[*orgAdminData]
	orgAdminMemberQuery     *ui.Signal[string]
	orgAdminMemberStatus    *ui.Signal[string]
	orgAdminMemberRole      *ui.Signal[string]
	orgAdminGroupQuery      *ui.Signal[string]
	orgAdminCollectionQuery *ui.Signal[string]
	orgAdminInviteReq       *ui.Signal[*orgInviteRequest]
	orgAdminMemberReq       *ui.Signal[*orgMemberRequest]
	orgAdminGroupReq        *ui.Signal[*orgGroupRequest]
	orgAdminAccessReq       *ui.Signal[*orgCollectionAccessRequest]
	orgAdminDeleteReq       *ui.Signal[*orgDeleteRequest]
	// orgAdminGen invalidates in-flight organization management loads when
	// the organization changes, the view closes, or the vault locks.
	orgAdminGen atomic.Uint64
	// orgAdminSettingsBusy serializes organization settings saves so rapid
	// edits can't overwrite each other or double-submit.
	orgAdminSettingsBusy *ui.Signal[bool]

	// selected is the chosen cipher's ID; selectedMany holds multi-selection.
	selected       *ui.Signal[string]
	selectedMany   *ui.Set[string]
	shown          *ui.Memo[[]vault.Cipher]
	chosenCipher   *ui.Memo[vault.Cipher]
	dragOverTarget *ui.Signal[string]

	// Send workspace state (filters, selection, dialogs, and local file store).
	sendTypeFilter     *ui.Signal[vault.SendTypeFilter]
	sendStatusFilter   *ui.Signal[vault.SendStatus]
	sendSortBy         *ui.Signal[vault.SendSortBy]
	sendQuery          *ui.Signal[string]
	sendSearchOpen     *ui.Signal[bool]
	sendTypeMenuOpen   *ui.Signal[bool]
	sendSortMenuOpen   *ui.Signal[bool]
	selectedSend       *ui.Signal[string]
	shownSends         *ui.Memo[[]vault.Send]
	chosenSend         *ui.Memo[vault.Send]
	sendEditorReq      *ui.Signal[*sendEditorRequest]
	sendPasswordPrompt *ui.Signal[*sendDownloadPrompt]
	localSendFilesMu   sync.Mutex
	localSendFiles     map[string][]byte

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

	// Password generator: the main-window standalone page, the editor
	// history modal, and the shared per-account encrypted history.
	generatorOpen            *ui.Signal[bool]
	generatorHistoryOpen     *ui.Signal[bool]
	generatorHistoryModal    *ui.Signal[*generatorHistoryModalRequest]
	generatorMain            *generatorState
	generatorHistory         []generatorHistoryEntry
	generatorHistoryRev      *ui.Signal[int]
	generatorHistoryReadOnly bool
	generatorRevealed        *ui.Set[string]

	// Import / Export dialogs and background task state.
	importOpen        *ui.Signal[bool]
	exportOpen        *ui.Signal[bool]
	exportBusy        *ui.Signal[bool]
	importBusy        *ui.Signal[bool]
	importProgress    *ui.Signal[bitwarden.ImportProgress]
	importCancel      context.CancelFunc
	exportKDFOverride crypto.KDFParams
	openFileDialogFn  func(mygo.OpenDialogOptions) ([]string, error)
	saveFileDialogFn  func(mygo.SaveDialogOptions) (string, error)

	// In-memory attachment binaries for local/test vaults without a remote server.
	localAttachmentsMu sync.Mutex
	localAttachments   map[string][]byte

	// session is the connection to the Vaultwarden server: its keys and
	// client. nil while the app runs on the seeded local vault (the
	// tests) or after signing out.
	session *bitwarden.Session
	// ctxP is the window's context, taken when the view is made, so a
	// goroutine can post its results back; nil in tests without a window.
	// An atomic pointer: the view sets it on the UI thread while a
	// goroutine may be reading it to post.
	ctxP atomic.Pointer[ui.Context]

	// syncing guards one sync at a time; syncPending coalesces a push that
	// arrives while a sync is already in flight so a follow-up sync runs once
	// it finishes. syncingSig, syncStatus and pushConnected are what the top
	// bar shows.
	syncing       atomic.Bool
	syncPending   atomic.Bool
	syncingSig    *ui.Signal[bool]
	syncStatus    *ui.Signal[string]
	pushConnected *ui.Signal[bool]
	// pushCancel and notifier are the live WebSocket notice listener.
	pushCancel context.CancelFunc
	notifier   *bitwarden.Notifier
	syncTimer  func()

	// loggingIn is true while the log-in or sign-up form waits on the
	// server; unlocking is true while the unlock form derives keys and
	// decrypts the local cache; authErr is the message under the form when
	// it failed.
	loggingIn *ui.Signal[bool]
	unlocking *ui.Signal[bool]
	authErr   *ui.Signal[string]
	// twoFactor is the pending two-step sign-in while the verification
	// code screen shows (nil on the log-in form); twoFactorSending is true
	// while an email code is being requested. twoFactorRemember is the
	// "Remember this device" choice shared by the view and deep-link
	// callbacks; twoFactorGen invalidates an in-flight sign-in or challenge
	// once the pending flow is cancelled or replaced. twoFactorWaiter
	// invalidates a stale browser wait (legacy Duo or timeout timer).
	twoFactor         *ui.Signal[*twoFactorPending]
	twoFactorSending  *ui.Signal[bool]
	twoFactorRemember *ui.Signal[bool]
	twoFactorGen      atomic.Uint64
	twoFactorWaiter   atomic.Uint64
	twoFactorMu       sync.Mutex
	twoFactorTimer    *time.Timer
	twoFactorCancel   context.CancelFunc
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
	// opening the system browser.
	openURLFn func(url string)

	// store persists the account metadata, user-key-sealed tokens, and
	// encrypted vault cache across restarts; nil in headless tests unless
	// explicitly configured.
	store        *persistStore
	deviceID     string
	lastSyncedAt time.Time

	// prefs holds machine preferences and reactive mirrors for the
	// standalone Preferences window.
	prefs                Preferences
	prefsTab             *ui.Signal[prefsTab]
	prefsRecording       *ui.Signal[bool]
	prefTheme            *ui.Signal[string]
	prefLocale           *ui.Signal[string]
	prefLaunchAtLogin    *ui.Signal[bool]
	prefStartMinimized   *ui.Signal[bool]
	prefAutoLock         *ui.Signal[string]
	prefLockScreen       *ui.Signal[bool]
	prefLockSleep        *ui.Signal[bool]
	prefTouchID          *ui.Signal[bool]
	prefPINUnlock        *ui.Signal[bool]
	prefPINRequireMaster *ui.Signal[bool]
	prefClipClear        *ui.Signal[string]
	prefQuickEnabled     *ui.Signal[bool]
	prefQuickShortcut    *ui.Signal[string]
	prefWeakThreshold    *ui.Signal[int]
	prefHIBPEnabled      *ui.Signal[bool]

	// Read-only local SSH agent: its lifecycle, a race-free snapshot of the
	// unlocked SSH keys (private key copies are dropped on lock/sign-out),
	// and the authorization prompt shown in the main window.
	sshAgent                 *sshagent.Server
	sshAgentEndpointOverride string
	sshMu                    sync.RWMutex
	sshUnlocked              bool
	sshMode                  string
	sshKeys                  []sshagent.Identity
	sshPromptReq             *ui.Signal[*sshPromptRequest]
	sshPromptSem             chan struct{}
	prefSSHAgentEnabled      *ui.Signal[bool]
	prefSSHAgentMode         *ui.Signal[string]
	prefSSHAgentEndpoint     *ui.Signal[string]
	prefSSHAgentErr          *ui.Signal[string]

	// Security watchtower state: whether the middle/right panes show the
	// report and one check's detail, which account/check is open, the item
	// an item detail was opened from, the daily recheck tick and the
	// derived per-account reports (never persisted, cleared with the vault).
	wtActive         *ui.Signal[bool]
	wtSelected       *ui.Signal[security.CheckKind]
	wtAccount        *ui.Signal[string]
	wtReturnCipher   *ui.Signal[string]
	wtScanTick       *ui.Signal[int]
	wtScanning       *ui.Signal[bool]
	wtHIBPRev        *ui.Signal[int]
	wtReports        *ui.Memo[[]wtAccountReport]
	hibp             *security.HIBPClient
	wtScores         *security.ItemScoreCache
	hibpDialogMain   *ui.Signal[hibpDialogMode]
	hibpDialogPrefs  *ui.Signal[hibpDialogMode]
	quickSecurityRev *ui.Signal[int]
	wtScanCancel     context.CancelFunc
	wtScanTimer      func()
	wtScanGen        uint64

	// Biometric (Touch ID) unlock state: primary hardware-backed Secure Enclave
	// mode plus automatic in-memory session-only fallback.
	bio                biounlock.Unlocker
	bioStatus          biounlock.Status
	bioMode            string // "", "hardware", "session"
	bioSessionKey      sessionKeyVault
	bioAutoPromptArmed bool
	bioCancel          context.CancelFunc
	bioAvailable       *ui.Signal[bool]
	bioModeSig         *ui.Signal[string]
	bioBusy            *ui.Signal[bool]
	bioErr             *ui.Signal[string]
	bioPrefsErr        *ui.Signal[string]
	bioPrefsNotice     *ui.Signal[string]
	bioCanUnlock       *ui.Signal[bool]

	// PIN unlock state: default session-only in-memory Argon2id envelope plus
	// optional persistent cold-start mode.
	pinMode           string // "", "session", "persistent"
	pinSessionKey     pinSessionVault
	pinGen            atomic.Uint64
	pinKDFOverride    crypto.PINKDFParams
	pinModeSig        *ui.Signal[string]
	pinBusy           *ui.Signal[bool]
	pinErr            *ui.Signal[string]
	pinPrefsErr       *ui.Signal[string]
	pinCanUnlock      *ui.Signal[bool]
	pinDialogOpen     *ui.Signal[bool]
	pinDialogChanging *ui.Signal[bool]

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

		sendTypeFilter:     ui.NewSignal(vault.SendFilterAll),
		sendStatusFilter:   ui.NewSignal(vault.SendStatusAll),
		sendSortBy:         ui.NewSignal(vault.SendSortDefault),
		sendQuery:          ui.NewSignal(""),
		sendSearchOpen:     ui.NewSignal(false),
		sendTypeMenuOpen:   ui.NewSignal(false),
		sendSortMenuOpen:   ui.NewSignal(false),
		selectedSend:       ui.NewSignal(""),
		sendEditorReq:      ui.NewSignal[*sendEditorRequest](nil),
		sendPasswordPrompt: ui.NewSignal[*sendDownloadPrompt](nil),

		globalQuery:  ui.NewSignal(""),
		globalOpen:   ui.NewSignal(false),
		globalCursor: ui.NewSignal(0),
		userMenuOpen: ui.NewSignal(false),
		locked:       ui.NewSignal(false),

		orgAdminOpen:            ui.NewSignal(false),
		orgAdminOrgID:           ui.NewSignal(""),
		orgAdminPage:            ui.NewSignal(orgAdminOverview),
		orgAdminLoading:         ui.NewSignal(false),
		orgAdminErr:             ui.NewSignal(""),
		orgAdminForbidden:       ui.NewSignal(false),
		orgAdminData:            ui.NewSignal[*orgAdminData](nil),
		orgAdminMemberQuery:     ui.NewSignal(""),
		orgAdminMemberStatus:    ui.NewSignal(""),
		orgAdminMemberRole:      ui.NewSignal(""),
		orgAdminGroupQuery:      ui.NewSignal(""),
		orgAdminCollectionQuery: ui.NewSignal(""),
		orgAdminInviteReq:       ui.NewSignal[*orgInviteRequest](nil),
		orgAdminMemberReq:       ui.NewSignal[*orgMemberRequest](nil),
		orgAdminGroupReq:        ui.NewSignal[*orgGroupRequest](nil),
		orgAdminAccessReq:       ui.NewSignal[*orgCollectionAccessRequest](nil),
		orgAdminDeleteReq:       ui.NewSignal[*orgDeleteRequest](nil),
		orgAdminSettingsBusy:    ui.NewSignal(false),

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

		generatorOpen:         ui.NewSignal(false),
		generatorHistoryOpen:  ui.NewSignal(false),
		generatorHistoryModal: ui.NewSignal[*generatorHistoryModalRequest](nil),
		generatorMain:         newGeneratorState(20),
		generatorHistoryRev:   ui.NewSignal(0),
		generatorRevealed:     ui.NewSet[string](),

		importOpen:       ui.NewSignal(false),
		exportOpen:       ui.NewSignal(false),
		transportOpen:    ui.NewSignal(false),
		transportRev:     ui.NewSignal(0),
		serverTransports: map[string]bitwarden.TransportOptions{},
		exportBusy:       ui.NewSignal(false),
		importBusy:       ui.NewSignal(false),
		importProgress:   ui.NewSignal(bitwarden.ImportProgress{}),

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

		accountDetailID:     ui.NewSignal(""),
		accountNotice:       ui.NewSignal(""),
		accountDialogOpen:   ui.NewSignal(false),
		accountDialogKind:   ui.NewSignal(""),
		accountDialogSlot:   ui.NewSignal(""),
		accountBusy:         ui.NewSignal(false),
		accountErr:          ui.NewSignal(""),
		accountDeleteStep:   ui.NewSignal(0),
		accountEmailStep:    ui.NewSignal(0),
		accountEmailSent:    ui.NewSignal(""),
		acctCurrentPw:       ui.NewSignal(""),
		acctNewPw:           ui.NewSignal(""),
		acctConfirmPw:       ui.NewSignal(""),
		acctShowCurrent:     ui.NewSignal(false),
		acctShowNew:         ui.NewSignal(false),
		acctShowConfirm:     ui.NewSignal(false),
		acctCurrentPwErr:    ui.NewSignal(""),
		acctNewPwErr:        ui.NewSignal(""),
		acctConfirmPwErr:    ui.NewSignal(""),
		acctNewEmail:        ui.NewSignal(""),
		acctConfirmEmail:    ui.NewSignal(""),
		acctNewEmailErr:     ui.NewSignal(""),
		acctConfirmEmailErr: ui.NewSignal(""),
		acctEmailCode:       ui.NewSignal(""),
		acctEmailCodeErr:    ui.NewSignal(""),
		acctDeleteEmail:     ui.NewSignal(""),
		acctDeleteEmailErr:  ui.NewSignal(""),
		acctKDFType:         ui.NewSignal(0),
		acctKDFIterations:   ui.NewSignal(""),
		acctArgonMemory:     ui.NewSignal(""),
		acctArgonIters:      ui.NewSignal(""),
		acctArgonParallel:   ui.NewSignal(""),
		acctKDFErr:          ui.NewSignal(""),

		revealed:      map[string]*ui.Signal[bool]{},
		expanded:      ui.NewSet[string](),
		collapsedOrgs: ui.NewSet[string](),
		expandedCols:  ui.NewSet[string](),
		railWidth:     ui.NewSignal[float32](196),
		listWidth:     ui.NewSignal[float32](266),

		syncingSig:        ui.NewSignal(false),
		syncStatus:        ui.NewSignal(""),
		pushConnected:     ui.NewSignal(false),
		loggingIn:         ui.NewSignal(false),
		unlocking:         ui.NewSignal(false),
		authErr:           ui.NewSignal(""),
		twoFactor:         ui.NewSignal[*twoFactorPending](nil),
		twoFactorSending:  ui.NewSignal(false),
		twoFactorRemember: ui.NewSignal(false),
		ctxReady:          make(chan struct{}),

		prefs:                defaultPreferences(),
		prefsTab:             ui.NewSignal(prefsGeneral),
		prefsRecording:       ui.NewSignal(false),
		prefTheme:            ui.NewSignal("system"),
		prefLocale:           ui.NewSignal(""),
		prefLaunchAtLogin:    ui.NewSignal(false),
		prefStartMinimized:   ui.NewSignal(false),
		prefAutoLock:         ui.NewSignal("15 minutes"),
		prefLockScreen:       ui.NewSignal(true),
		prefLockSleep:        ui.NewSignal(true),
		prefTouchID:          ui.NewSignal(false),
		prefPINUnlock:        ui.NewSignal(false),
		prefPINRequireMaster: ui.NewSignal(true),
		prefClipClear:        ui.NewSignal("30 seconds"),
		prefQuickEnabled:     ui.NewSignal(true),
		prefQuickShortcut:    ui.NewSignal(launcher.Shortcut),
		prefWeakThreshold:    ui.NewSignal(security.DefaultWeakThreshold),
		prefHIBPEnabled:      ui.NewSignal(false),

		sshPromptReq:         ui.NewSignal[*sshPromptRequest](nil),
		sshPromptSem:         make(chan struct{}, 1),
		prefSSHAgentEnabled:  ui.NewSignal(false),
		prefSSHAgentMode:     ui.NewSignal(string(sshagent.ModeAsk)),
		prefSSHAgentEndpoint: ui.NewSignal(""),
		prefSSHAgentErr:      ui.NewSignal(""),

		wtActive:         ui.NewSignal(false),
		wtSelected:       ui.NewSignal[security.CheckKind](""),
		wtAccount:        ui.NewSignal(""),
		wtReturnCipher:   ui.NewSignal(""),
		wtScanTick:       ui.NewSignal(0),
		wtScanning:       ui.NewSignal(false),
		wtHIBPRev:        ui.NewSignal(0),
		hibp:             security.NewHIBPClient(security.HIBPOptions{UserAgent: "vanguard/" + appVersion}),
		wtScores:         security.NewItemScoreCache(),
		hibpDialogMain:   ui.NewSignal(hibpDialogClosed),
		hibpDialogPrefs:  ui.NewSignal(hibpDialogClosed),
		quickSecurityRev: ui.NewSignal(0),

		bioAvailable:   ui.NewSignal(false),
		bioModeSig:     ui.NewSignal(""),
		bioBusy:        ui.NewSignal(false),
		bioErr:         ui.NewSignal(""),
		bioPrefsErr:    ui.NewSignal(""),
		bioPrefsNotice: ui.NewSignal(""),
		bioCanUnlock:   ui.NewSignal(false),

		pinModeSig:        ui.NewSignal(""),
		pinBusy:           ui.NewSignal(false),
		pinErr:            ui.NewSignal(""),
		pinPrefsErr:       ui.NewSignal(""),
		pinCanUnlock:      ui.NewSignal(false),
		pinDialogOpen:     ui.NewSignal(false),
		pinDialogChanging: ui.NewSignal(false),

		pasteNeedsPerm: ui.NewSignal(false),
		pasteHasPerm:   ui.NewSignal(false),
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

// sameVault reports whether two vaults hold the same folders, organizations,
// collections, and ciphers. The vault signal notifies on every write, and the
// memos reading it decide what actually changed.
func sameVault(x, y vault.Vault) bool {
	if len(x.Folders) != len(y.Folders) ||
		len(x.Organizations) != len(y.Organizations) ||
		len(x.Collections) != len(y.Collections) ||
		len(x.Ciphers) != len(y.Ciphers) ||
		len(x.Sends) != len(y.Sends) {
		return false
	}
	for i := range x.Folders {
		if x.Folders[i] != y.Folders[i] {
			return false
		}
	}
	for i := range x.Organizations {
		if x.Organizations[i] != y.Organizations[i] {
			return false
		}
	}
	for i := range x.Collections {
		if x.Collections[i] != y.Collections[i] {
			return false
		}
	}
	for i := range x.Ciphers {
		if !reflect.DeepEqual(x.Ciphers[i], y.Ciphers[i]) {
			return false
		}
	}
	for i := range x.Sends {
		if !reflect.DeepEqual(x.Sends[i], y.Sends[i]) {
			return false
		}
	}
	return reflect.DeepEqual(x.Security, y.Security)
}

func sameSends(x, y []vault.Send) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !reflect.DeepEqual(x[i], y[i]) {
			return false
		}
	}
	return true
}

func sameSendValue(x, y vault.Send) bool {
	return reflect.DeepEqual(x, y)
}

// sameCiphers reports whether two lists of ciphers are the same items with
// the same contents: a cipher holds slices and pointers, so == does not
// compare it.
func sameCiphers(x, y []vault.Cipher) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !reflect.DeepEqual(x[i], y[i]) {
			return false
		}
	}
	return true
}

// sameCipherValue reports whether two ciphers are the same item with the
// same contents, as sameCiphers compares one.
func sameCipherValue(x, y vault.Cipher) bool {
	return reflect.DeepEqual(x, y)
}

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
	if a.openURLFn != nil {
		a.openURLFn(url)
		return
	}
	openURL(url)
}
