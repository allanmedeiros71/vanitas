// Package app is the root Bubble Tea model: it lays out the shell, routes keys through the keymap
// registry and owns the overlays, focus and theme.
package app

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/clipboard"
	"github.com/allanmedeiros71/vanitas/internal/config"
	"github.com/allanmedeiros71/vanitas/internal/conn"
	"github.com/allanmedeiros71/vanitas/internal/keymap"
	"github.com/allanmedeiros71/vanitas/internal/ui/confirm"
	"github.com/allanmedeiros71/vanitas/internal/ui/connpicker"
	"github.com/allanmedeiros71/vanitas/internal/ui/editor"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
	"github.com/allanmedeiros71/vanitas/internal/ui/help"
	"github.com/allanmedeiros71/vanitas/internal/ui/palette"
	"github.com/allanmedeiros71/vanitas/internal/ui/prompt"
	"github.com/allanmedeiros71/vanitas/internal/ui/safe"
	"github.com/allanmedeiros71/vanitas/internal/ui/theme"
)

// Options is everything the app needs, already loaded, so tests never touch the real home.
type Options struct {
	Paths    config.Paths
	Settings config.Settings
	Registry *keymap.Registry
	Theme    theme.Theme
	Warnings []string
	NoColor  bool
	// Store holds the saved connections and Resolver turns them into a db.Config.
	Store    *conn.Store
	Resolver conn.Resolver
	// Start is what the app does first; the zero value is the plain shell.
	Start Start
	// Clipboard copies the grid's text; the zero value uses OSC 52 only.
	Clipboard clipboard.Copier
	// ExternalEditor is the resolved command of leader E; unlike the setting it is never saved.
	ExternalEditor string
}

// copiedMsg reports a finished copy; what names the copied thing for the status line.
type copiedMsg struct{ what string }

type panel int

const (
	panelExplorer panel = iota
	panelEditor
	panelResults
	panelCount
)

var panelNames = [panelCount]string{"Explorer", "Editor", "Results"}

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayHelp
	overlayLeader
	overlayPrompt
	overlayConfirm
	overlayModal
)

type statusKind int

const (
	statusInfo statusKind = iota
	statusWarning
	statusError
	statusSuccess
)

// Model is the root model. Its zero value is safe to use: it renders nothing until it knows the
// window size and falls back to the default keymap.
type Model struct {
	opts           Options
	st             theme.Styles
	focus          panel
	explorerHidden bool
	overlay        overlayKind
	helpModal      help.Modal
	leader         palette.Leader
	width, height  int
	status         string
	statusKind     statusKind
	session        session
	prompt         prompt.Model
	pending        *conn.Target // the target the password prompt is for
	picker         connpicker.Model
	pickerOpen     bool // the picker replaces the body; overlays still open over it
	confirm        confirm.Model
	deleting       string      // the connection the delete confirmation is for
	confirming     confirmKind // the question the confirm dialog asks
	form           connpicker.Form
	formOpen       bool // the connection form replaces the picker
	explorer       explorer.Model
	explorerGen    int // generation of the current explorer; messages of another are ignored
	completion     completionState
	tabs           []workTab
	driver         string // the driver name of the open connection
	modal          modal  // the open modal overlay, when overlay is overlayModal
	modalFocus     panel  // the focus to restore when the modal closes
	activeTab      int
	nextTabID      int
	state          *stateHolder // state.db, shared by the copies of the model
	stateKey       string       // the open connection's key in state.db, "" without one
	persistGen     int          // generation of the pending debounced save
	fileBusy       int          // file commands started whose result has not come back
	pendingSave    *pendingSave // the save the overwrite question is about
	externalOpen   bool         // the external editor was asked for and has not come back
	// register is what y and d keep for p: one for the session, shared by the tabs, in memory only
	register *editor.Register
}

// New builds the root model from loaded options.
func New(opts Options) Model {
	m := Model{opts: opts, st: theme.NewStyles(opts.Theme, opts.NoColor), state: &stateHolder{path: opts.Paths.State}, register: &editor.Register{}}
	switch {
	case len(opts.Warnings) > 0:
		m.status = strings.Join(opts.Warnings, " · ")
		m.statusKind = statusWarning
	case opts.Start.Target != nil:
		m.status = "Connecting to " + opts.Start.Target.Conn.Name + "…"
	}
	if opts.Start.Picker {
		m = m.openPicker("")
	}
	return m
}

// Focused names the focused panel: Explorer, Editor or Results.
func (m Model) Focused() string { return panelNames[m.focus] }

// Update implements tea.Model: the update, then the saving and restoring of the query tabs.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd, ok := m.onHistoryMsg(msg)
	if !ok {
		var n tea.Model
		n, cmd = m.update(msg)
		next = n.(Model)
	}
	return next.afterUpdate(m, msg, cmd)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case help.ClosedMsg, palette.LeaderClosedMsg:
		m.overlay = overlayNone
	case palette.LeaderSelectedMsg:
		m.overlay = overlayNone
		return m.runLeader(msg.Action)
	case settingsSavedMsg:
		m = m.onSaved(msg)
	case connectResultMsg:
		return m.onConnectedTabs(msg)
	case disconnectedMsg:
		m = m.onDisconnected(msg)
	case prompt.SubmittedMsg, prompt.CancelledMsg:
		return m.onPrompt(msg)
	case connpicker.ConnectMsg, connpicker.TestMsg, connpicker.DeleteMsg, connpicker.ClosedMsg,
		connpicker.AddMsg, connpicker.EditMsg, editReadyMsg, connpicker.SaveMsg, connpicker.FormTestMsg,
		connpicker.FormCancelledMsg, connSavedMsg:
		return m.onPickerMsg(msg)
	case tea.PasteMsg:
		return m.onPaste(msg)
	case confirm.YesMsg, confirm.NoMsg:
		return m.onConfirm(msg)
	case testResultMsg:
		m = m.onTested(msg)
	case deletedMsg:
		return m.onDeleted(msg)
	default:
		// the table tabs' messages, then the explorer's own (loads, ticks); anything else is ignored
		return m.onTableMsg(msg)
	}
	return m, nil
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	if m.width == 0 && m.height == 0 {
		return ""
	}
	if m.tooSmall() {
		return m.smallView()
	}
	g := layout(m.width, m.height, !m.explorerHidden)
	titleStyle := m.st.Title
	if m.session.production {
		titleStyle = m.st.TitleProduction
	}
	title := titleStyle.Render(m.titleText())
	return strings.Join([]string{
		fitLine(title, m.width),
		m.bodyView(g),
		m.statusBar(),
		fitLine(m.footer(), m.width),
	}, "\n")
}

func (m Model) statusBar() string {
	style := m.st.Status
	switch m.statusKind {
	case statusWarning:
		style = m.st.StatusWarning
	case statusError:
		style = m.st.StatusError
	case statusSuccess:
		style = m.st.StatusSuccess
	}
	// a driver error may span several lines; the status bar is one line
	text := m.status
	if m.hasTab() || m.activeQueryOK() {
		text = m.tabStatus()
	}
	oneLine := safe.Text(strings.Join(strings.Fields(text), " "))
	return fitLine(style.Render(ansi.Truncate(oneLine, m.width, "…")), m.width)
}

// footer shows the footer-flagged bindings of the open overlay, or of the focused scope then global.
func (m Model) footer() string {
	reg := m.registry()
	var scopes []keymap.Scope
	switch {
	case m.overlay == overlayHelp:
		scopes = []keymap.Scope{keymap.ScopeHelp}
	case m.overlay == overlayLeader:
		scopes = []keymap.Scope{keymap.ScopeLeader}
	case m.overlay == overlayPrompt:
		scopes = []keymap.Scope{keymap.ScopePrompt}
	case m.overlay == overlayModal:
		scopes = []keymap.Scope{m.modal.Scope()}
	case m.overlay == overlayConfirm:
		return help.RenderFooter(confirmFooter(m.confirming, reg.Bindings(keymap.ScopeConfirm)), m.width, m.st)
	case m.formOpen:
		scopes = []keymap.Scope{keymap.ScopeConnForm}
	case m.pickerOpen:
		scopes = []keymap.Scope{keymap.ScopeConnPicker, keymap.ScopeGlobal}
	case m.panelFooter() != nil:
		return help.RenderFooter(m.panelFooter(), m.width, m.st)
	default:
		scopes = []keymap.Scope{m.focusScope(), keymap.ScopeGlobal}
	}
	var bs []key.Binding
	for _, sc := range scopes {
		for _, b := range reg.Bindings(sc) {
			// with the picker open only help of the global keys works, so only it is shown
			if b.Footer && (!m.pickerOpen || sc != keymap.ScopeGlobal || b.Action == actHelp) {
				bs = append(bs, b.Binding)
			}
		}
	}
	return help.RenderFooter(bs, m.width, m.st)
}
