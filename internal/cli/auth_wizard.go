package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

// ErrSetupCanceled indicates the user exited the interactive OAuth setup wizard.
var ErrSetupCanceled = errors.New("setup canceled")

const defaultAppNameSuggestion = "42-cli"

type wizardStep int

const (
	wizardStepLang wizardStep = iota
	wizardStepApp
	wizardStepCreds
)

type copyFunc func(text string, out io.Writer) (string, error)

type authWizardModel struct {
	cfg           *config.Config
	flags         *loginFlags
	isFirstSetup  bool
	hasLangStep   bool
	step          wizardStep
	langs         []i18n.LangInfo
	langCursor    int
	prevLang      string
	setupURL      string
	openBrowser   func(string) error
	copyFn        copyFunc
	out           io.Writer
	width         int
	browserStatus string
	browserErr    bool
	nameCopied    string
	uriCopied     string
	activeField   int
	uidInput      string
	secretInput   string
	redirectInput string
	hasRedirect   bool
	errMsg        string
	done          bool
	canceled      bool
}

func newAuthWizardModel(
	cfg *config.Config,
	flags *loginFlags,
	openBrowser func(string) error,
	copyFn copyFunc,
	out io.Writer,
) authWizardModel {
	if flags == nil {
		flags = &loginFlags{}
	}
	cfg.Normalize()

	isFirst := cfg.ClientID == "" && cfg.ClientSecret == ""
	setupURL := intraOAuthAppsURL
	if isFirst {
		setupURL = intraNewOAuthAppURL
	}

	hasLangStep := cfg.Language == "" || flags.reconfigure
	startStep := wizardStepApp
	if hasLangStep {
		startStep = wizardStepLang
	}

	langs := i18n.Supported()
	langCursor := 0
	targetLang := cfg.Language
	if targetLang == "" {
		targetLang = i18n.Current()
	}
	for i, l := range langs {
		if l.Code == targetLang {
			langCursor = i
			break
		}
	}

	hasRedirect := flags.reconfigure && flags.redirectURI == ""

	return authWizardModel{
		cfg:           cfg,
		flags:         flags,
		isFirstSetup:  isFirst,
		hasLangStep:   hasLangStep,
		step:          startStep,
		langs:         langs,
		langCursor:    langCursor,
		prevLang:      i18n.Current(),
		setupURL:      setupURL,
		openBrowser:   openBrowser,
		copyFn:        copyFn,
		out:           out,
		width:         72,
		uidInput:      cfg.ClientID,
		redirectInput: cfg.RedirectURI,
		hasRedirect:   hasRedirect,
	}
}

func (m authWizardModel) Init() tea.Cmd {
	return nil
}

func (m authWizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = clampInt(msg.Width-4, 48, 80)
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			m.canceled = true
			return m, tea.Quit
		}

		switch m.step {
		case wizardStepLang:
			return m.updateLangStep(msg)
		case wizardStepApp:
			return m.updateAppStep(msg)
		case wizardStepCreds:
			return m.updateCredsStep(msg)
		}
	}
	return m, nil
}

func (m authWizardModel) updateLangStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyUp:
		if len(m.langs) > 0 {
			m.langCursor = (m.langCursor - 1 + len(m.langs)) % len(m.langs)
			i18n.Set(m.langs[m.langCursor].Code)
		}
		return m, nil
	case tea.KeyDown:
		if len(m.langs) > 0 {
			m.langCursor = (m.langCursor + 1) % len(m.langs)
			i18n.Set(m.langs[m.langCursor].Code)
		}
		return m, nil
	case tea.KeyEnter:
		if m.langCursor >= 0 && m.langCursor < len(m.langs) {
			code := m.langs[m.langCursor].Code
			m.cfg.Language = code
			i18n.Set(code)
		}
		m.step = wizardStepApp
		return m, nil
	case tea.KeyRunes:
		r := string(msg.Runes)
		switch r {
		case "k", "K":
			m.langCursor = (m.langCursor - 1 + len(m.langs)) % len(m.langs)
			i18n.Set(m.langs[m.langCursor].Code)
		case "j", "J":
			m.langCursor = (m.langCursor + 1) % len(m.langs)
			i18n.Set(m.langs[m.langCursor].Code)
		case "1", "2", "3", "4", "5":
			idx := int(r[0] - '1')
			if idx >= 0 && idx < len(m.langs) {
				m.langCursor = idx
				i18n.Set(m.langs[m.langCursor].Code)
			}
		}
	}
	return m, nil
}

func (m authWizardModel) updateAppStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		m.step = wizardStepCreds
		m.errMsg = ""
		return m, nil
	case tea.KeyLeft:
		if m.hasLangStep {
			m.step = wizardStepLang
		}
		return m, nil
	case tea.KeyRunes:
		switch strings.ToLower(string(msg.Runes)) {
		case "o":
			if m.openBrowser != nil {
				if err := m.openBrowser(m.setupURL); err != nil {
					m.browserStatus = i18n.T("wizard.step2.open_failed", err)
					m.browserErr = true
				} else {
					m.browserStatus = i18n.T("wizard.step2.opened")
					m.browserErr = false
				}
			}
		case "1":
			m.nameCopied = m.performCopy(defaultAppNameSuggestion)
		case "2":
			m.uriCopied = m.performCopy(m.cfg.RedirectURI)
		case "b":
			if m.hasLangStep {
				m.step = wizardStepLang
			}
		}
	}
	return m, nil
}

func (m *authWizardModel) performCopy(val string) string {
	if m.copyFn == nil {
		return i18n.T("wizard.step2.copy_failed")
	}
	method, err := m.copyFn(val, m.out)
	if err != nil {
		return i18n.T("wizard.step2.copy_failed")
	}
	if method == "osc52" {
		return i18n.T("wizard.step2.copied_osc52")
	}
	return i18n.T("wizard.step2.copied")
}

func (m authWizardModel) maxFields() int {
	if m.hasRedirect {
		return 3
	}
	return 2
}

func (m authWizardModel) updateCredsStep(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	fieldCount := m.maxFields()

	switch msg.Type {
	case tea.KeyTab, tea.KeyDown:
		m.activeField = (m.activeField + 1) % fieldCount
		m.errMsg = ""
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.activeField = (m.activeField - 1 + fieldCount) % fieldCount
		m.errMsg = ""
		return m, nil

	case tea.KeyLeft:
		m.step = wizardStepApp
		m.errMsg = ""
		return m, nil

	case tea.KeyEnter:
		if m.activeField < fieldCount-1 {
			m.activeField++
			m.errMsg = ""
			return m, nil
		}
		return m.submitCreds()

	case tea.KeyBackspace, tea.KeyCtrlH:
		m.popActiveRune()
		m.errMsg = ""
		return m, nil

	case tea.KeyRunes, tea.KeySpace:
		m.appendActiveText(string(msg.Runes))
		m.errMsg = ""
		return m, nil
	}
	return m, nil
}

func (m *authWizardModel) appendActiveText(s string) {
	cleaned := strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
	switch m.activeField {
	case 0:
		m.uidInput += cleaned
	case 1:
		m.secretInput += cleaned
	case 2:
		m.redirectInput += cleaned
	}
}

func (m *authWizardModel) popActiveRune() {
	pop := func(s string) string {
		if s == "" {
			return ""
		}
		r := []rune(s)
		return string(r[:len(r)-1])
	}
	switch m.activeField {
	case 0:
		m.uidInput = pop(m.uidInput)
	case 1:
		m.secretInput = pop(m.secretInput)
	case 2:
		m.redirectInput = pop(m.redirectInput)
	}
}

func (m authWizardModel) submitCreds() (tea.Model, tea.Cmd) {
	uid := strings.TrimSpace(m.uidInput)
	secret := strings.TrimSpace(m.secretInput)
	if m.flags.reconfigure && secret == "" {
		secret = m.cfg.ClientSecret
	}
	if uid == "" || secret == "" {
		m.errMsg = i18n.T("wizard.step3.err_required")
		if uid == "" {
			m.activeField = 0
		} else {
			m.activeField = 1
		}
		return m, nil
	}

	m.cfg.ClientID = uid
	m.cfg.ClientSecret = secret
	if m.hasRedirect {
		if redir := strings.TrimSpace(m.redirectInput); redir != "" {
			m.cfg.RedirectURI = redir
		}
	}
	m.cfg.Normalize()
	m.done = true
	return m, tea.Quit
}

func (m authWizardModel) View() string {
	accent := lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"}
	okColor := lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"}
	warnColor := lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"}
	errColor := lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"}
	mutedColor := lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"}

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(accent)
	boldStyle := lipgloss.NewStyle().Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(mutedColor)
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(okColor)
	warnStyle := lipgloss.NewStyle().Foreground(warnColor)
	errStyle := lipgloss.NewStyle().Bold(true).Foreground(errColor)
	badgeStyle := lipgloss.NewStyle().Bold(true).
		Foreground(lipgloss.Color("#FFFFFF")).
		Background(accent).
		Padding(0, 1)
	keyChipStyle := lipgloss.NewStyle().Bold(true).
		Foreground(accent)

	innerW := clampInt(m.width-6, 42, 72)

	titleKey := "wizard.title.first"
	if !m.isFirstSetup {
		titleKey = "wizard.title.reconfig"
	}

	totalSteps := 2
	curStep := 1
	if m.hasLangStep {
		totalSteps = 3
		curStep = int(m.step) + 1
	} else if m.step == wizardStepCreds {
		curStep = 2
	}

	headerLeft := badgeStyle.Render("42") + "  " + boldStyle.Render(i18n.T(titleKey))
	headerRight := mutedStyle.Render(i18n.T("wizard.step_of", curStep, totalSteps))
	gap := maxInt(innerW-lipgloss.Width(headerLeft)-lipgloss.Width(headerRight), 2)
	header := headerLeft + strings.Repeat(" ", gap) + headerRight

	progressBar := m.renderStepProgress(accentStyle, okStyle, mutedStyle)

	var body []string
	body = append(body, header, progressBar, "")

	switch m.step {
	case wizardStepLang:
		body = append(body, accentStyle.Render(i18n.T("wizard.step1.title")))
		body = append(body, mutedStyle.Render(i18n.T("wizard.step1.subtitle")), "")
		for i, l := range m.langs {
			num := mutedStyle.Render(fmt.Sprintf("[%d]", i+1))
			if i == m.langCursor {
				body = append(body, fmt.Sprintf("  %s %s %s", accentStyle.Render("▸"), num, accentStyle.Render(l.Name+" ("+l.Code+")")))
			} else {
				body = append(body, fmt.Sprintf("    %s %s", num, l.Name+" "+mutedStyle.Render("("+l.Code+")")))
			}
		}
		body = append(body, "", mutedStyle.Render(i18n.T("wizard.step1.hint")))

	case wizardStepApp:
		stTitle := "wizard.step2.title"
		stSub := "wizard.step2.subtitle"
		if !m.isFirstSetup {
			stTitle = "wizard.step2.title_reconfig"
			stSub = "wizard.step2.subtitle_reconfig"
		}
		body = append(body, accentStyle.Render(i18n.T(stTitle)))
		body = append(body, mutedStyle.Render(i18n.T(stSub)), "")

		urlLine := fmt.Sprintf("  %-14s %s  %s",
			mutedStyle.Render(i18n.T("wizard.step2.url_label")+":"),
			keyChipStyle.Render(i18n.T("wizard.step2.btn_open")),
			mutedStyle.Render(m.setupURL),
		)
		body = append(body, urlLine)
		if m.browserStatus != "" {
			if m.browserErr {
				body = append(body, "                 "+warnStyle.Render(m.browserStatus))
			} else {
				body = append(body, "                 "+okStyle.Render(m.browserStatus))
			}
		}

		if m.isFirstSetup {
			nameLine := fmt.Sprintf("  %-14s %s  %s",
				mutedStyle.Render(i18n.T("wizard.step2.name_label")+":"),
				boldStyle.Render(defaultAppNameSuggestion),
				keyChipStyle.Render(i18n.T("wizard.step2.btn_copy_name")),
			)
			if m.nameCopied != "" {
				nameLine += "  " + okStyle.Render(m.nameCopied)
			}
			body = append(body, nameLine)
		}

		uriLine := fmt.Sprintf("  %-14s %s  %s",
			mutedStyle.Render(i18n.T("wizard.step2.redirect_label")+":"),
			boldStyle.Render(m.cfg.RedirectURI),
			keyChipStyle.Render(i18n.T("wizard.step2.btn_copy_redirect")),
		)
		if m.uriCopied != "" {
			uriLine += "  " + okStyle.Render(m.uriCopied)
		}
		body = append(body, uriLine)

		body = append(body, "", warnStyle.Render(i18n.T("wizard.step2.tip")), "")
		hintKey := "wizard.step2.hint"
		if !m.hasLangStep {
			hintKey = "wizard.step2.hint_noback"
		}
		body = append(body, mutedStyle.Render(i18n.T(hintKey)))

	case wizardStepCreds:
		body = append(body, accentStyle.Render(i18n.T("wizard.step3.title")))
		body = append(body, mutedStyle.Render(i18n.T("wizard.step3.subtitle")), "")

		body = append(body, m.renderInputField(
			0,
			i18n.T("wizard.step3.uid_label"),
			m.uidInput,
			i18n.T("wizard.step3.uid_placeholder"),
			false,
			accentStyle, boldStyle, mutedStyle,
		))

		secretPlaceholder := i18n.T("wizard.step3.secret_placeholder")
		if m.flags.reconfigure && m.cfg.ClientSecret != "" {
			secretPlaceholder = i18n.T("wizard.step3.keep_hint")
		}
		body = append(body, m.renderInputField(
			1,
			i18n.T("wizard.step3.secret_label"),
			m.secretInput,
			secretPlaceholder,
			true,
			accentStyle, boldStyle, mutedStyle,
		))

		if m.hasRedirect {
			body = append(body, m.renderInputField(
				2,
				i18n.T("wizard.step3.redirect_label"),
				m.redirectInput,
				m.cfg.RedirectURI,
				false,
				accentStyle, boldStyle, mutedStyle,
			))
		}

		if m.errMsg != "" {
			body = append(body, "", errStyle.Render("✗ "+m.errMsg))
		}
		body = append(body, "", mutedStyle.Render(i18n.T("wizard.step3.hint")))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(m.width).
		Render(strings.Join(body, "\n"))

	return "\n" + box + "\n"
}

func (m authWizardModel) renderStepProgress(accentStyle, okStyle, mutedStyle lipgloss.Style) string {
	type stepDef struct {
		step  wizardStep
		label string
	}
	var defs []stepDef
	if m.hasLangStep {
		defs = append(defs, stepDef{wizardStepLang, "1 " + i18n.T("wizard.step1.title")})
		defs = append(defs, stepDef{wizardStepApp, "2 OAuth App"})
		defs = append(defs, stepDef{wizardStepCreds, "3 Credentials"})
	} else {
		defs = append(defs, stepDef{wizardStepApp, "1 OAuth App"})
		defs = append(defs, stepDef{wizardStepCreds, "2 Credentials"})
	}

	parts := make([]string, 0, len(defs))
	for _, d := range defs {
		switch {
		case d.step < m.step:
			parts = append(parts, okStyle.Render("✓ "+d.label))
		case d.step == m.step:
			parts = append(parts, accentStyle.Render("● "+d.label))
		default:
			parts = append(parts, mutedStyle.Render("○ "+d.label))
		}
	}
	return strings.Join(parts, mutedStyle.Render("  →  "))
}

func (m authWizardModel) renderInputField(
	idx int,
	label string,
	value string,
	placeholder string,
	secret bool,
	accentStyle, boldStyle, mutedStyle lipgloss.Style,
) string {
	focused := m.activeField == idx
	prefix := "  "
	labelStyle := mutedStyle
	if focused {
		prefix = accentStyle.Render("▸ ")
		labelStyle = boldStyle
	}

	display := value
	if secret && value != "" {
		n := utf8.RuneCountInString(value)
		if n > 28 {
			n = 28
		}
		display = strings.Repeat("•", n)
	}

	var renderedVal string
	if display == "" {
		renderedVal = mutedStyle.Render(placeholder)
		if focused {
			renderedVal = accentStyle.Render("▏") + renderedVal
		}
	} else {
		renderedVal = boldStyle.Render(display)
		if focused {
			renderedVal += accentStyle.Render("▏")
		}
	}

	return fmt.Sprintf("%s%-15s %s", prefix, labelStyle.Render(label+":"), renderedVal)
}

func runAuthWizard(
	cfg *config.Config,
	flags *loginFlags,
	openBrowser func(string) error,
	copyFn copyFunc,
	out io.Writer,
) error {
	m := newAuthWizardModel(cfg, flags, openBrowser, copyFn, out)
	var opts []tea.ProgramOption
	if out != nil {
		opts = append(opts, tea.WithOutput(out))
	}
	finalModel, err := tea.NewProgram(m, opts...).Run()
	if err != nil {
		return err
	}
	res, ok := finalModel.(authWizardModel)
	if !ok {
		return ErrSetupCanceled
	}
	if res.canceled || !res.done {
		if res.prevLang != "" {
			i18n.Set(res.prevLang)
		}
		return ErrSetupCanceled
	}
	return nil
}
