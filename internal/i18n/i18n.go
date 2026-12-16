// Package i18n provides multi-language message translations for the CLI and TUI.
package i18n

import (
	"fmt"
	"strings"
	"sync"
)

// LangInfo describes a supported display language.
type LangInfo struct {
	Code string
	Name string
}

var supported = []LangInfo{
	{Code: "en", Name: "English"},
	{Code: "tr", Name: "Türkçe"},
	{Code: "fr", Name: "Français"},
	{Code: "es", Name: "Español"},
	{Code: "pt", Name: "Português"},
}

var (
	mu          sync.RWMutex
	currentLang = "en"
)

// Supported returns the ordered list of supported languages.
func Supported() []LangInfo {
	out := make([]LangInfo, len(supported))
	copy(out, supported)
	return out
}

// Normalize maps a locale or language tag (e.g. "tr_TR.UTF-8") to a supported code if possible.
func Normalize(code string) string {
	s := strings.ToLower(strings.TrimSpace(code))
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "._-@"); i > 0 {
		s = s[:i]
	}
	return s
}

// IsValid reports whether code corresponds to a supported language.
func IsValid(code string) bool {
	norm := Normalize(code)
	for _, l := range supported {
		if l.Code == norm {
			return true
		}
	}
	return false
}

// NameFor returns the native display name for a language code.
func NameFor(code string) string {
	norm := Normalize(code)
	for _, l := range supported {
		if l.Code == norm {
			return l.Name
		}
	}
	return code
}

// Set changes the active display language and reports whether code was valid.
func Set(code string) bool {
	norm := Normalize(code)
	if !IsValid(norm) {
		return false
	}
	mu.Lock()
	currentLang = norm
	mu.Unlock()
	return true
}

// Current returns the active 2-letter language code.
func Current() string {
	mu.RLock()
	lang := currentLang
	mu.RUnlock()
	return lang
}

// T looks up the translated template for key in the active language (falling back to English)
// and formats it with args when provided.
func T(key string, args ...any) string {
	lang := Current()
	tmpl := ""
	if table, ok := messages[lang]; ok {
		tmpl = table[key]
	}
	if tmpl == "" {
		if enTable, ok := messages["en"]; ok {
			tmpl = enTable[key]
		}
	}
	if tmpl == "" {
		tmpl = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(tmpl, args...)
	}
	return tmpl
}

var messages = map[string]map[string]string{
	"en": {
		"wizard.title.first":              "42 Intra CLI Setup",
		"wizard.title.reconfig":           "Update 42 Intra Credentials",
		"wizard.step_of":                  "Step %d of %d",
		"wizard.step1.title":              "Choose your language",
		"wizard.step1.subtitle":           "Applies to the CLI, setup wizard, and dashboard. Change anytime with 'intra lang'.",
		"wizard.step1.hint":               "↑/↓ select  •  Enter continue  •  Esc cancel",
		"wizard.step2.title":              "Create your 42 OAuth App",
		"wizard.step2.title_reconfig":     "Open your 42 OAuth App",
		"wizard.step2.subtitle":           "Each student uses their own 42 app so tokens stay local and rate limits are never shared.",
		"wizard.step2.subtitle_reconfig":  "Select your existing app and copy the refreshed Client Secret.",
		"wizard.step2.url_label":          "OAuth Page",
		"wizard.step2.name_label":         "App Name",
		"wizard.step2.redirect_label":     "Redirect URI",
		"wizard.step2.btn_open":           "[o] Open in Browser",
		"wizard.step2.btn_copy_name":      "[1] Copy Name",
		"wizard.step2.btn_copy_redirect":  "[2] Copy URI",
		"wizard.step2.opened":             "✓ Browser opened",
		"wizard.step2.open_failed":        "! Open URL manually (%s)",
		"wizard.step2.copied":             "✓ Copied!",
		"wizard.step2.copied_osc52":       "✓ Sent to terminal clipboard",
		"wizard.step2.copy_failed":        "! Copy failed — type manually",
		"wizard.step2.tip":                "Tip: 42 Intra rotates Client Secrets monthly. Run 'intra auth login --reconfigure' if refresh fails.",
		"wizard.step2.hint":               "o open browser  •  1/2 copy fields  •  Enter next  •  ← back  •  Esc cancel",
		"wizard.step2.hint_noback":        "o open browser  •  1/2 copy fields  •  Enter next  •  Esc cancel",
		"wizard.step3.title":              "Paste Application Credentials",
		"wizard.step3.subtitle":           "After clicking Submit on 42 Intra, copy your UID and Secret below (saved locally with 0600 permissions).",
		"wizard.step3.uid_label":          "Client UID",
		"wizard.step3.secret_label":       "Client Secret",
		"wizard.step3.redirect_label":     "Redirect URI",
		"wizard.step3.uid_placeholder":    "paste Client UID here...",
		"wizard.step3.secret_placeholder": "paste Client Secret here...",
		"wizard.step3.keep_hint":          "(leave blank to keep current)",
		"wizard.step3.err_required":       "Both Client UID and Client Secret are required.",
		"wizard.step3.hint":               "Tab/↑/↓ switch field  •  Paste (Cmd/Ctrl+V)  •  Enter continue  •  ← back  •  Esc cancel",
		"wizard.canceled":                 "Setup canceled. Run 'intra auth login' whenever you're ready.",

		"auth.saved_config":     "Configuration saved to %s",
		"auth.authorizing":      "Opening 42 Intra in your browser to authorize...",
		"auth.logged_in":        "Logged in as %s (%s)",
		"auth.logged_in_no_me":  "Logged in and token saved to %s (could not fetch /v2/me: %v)",
		"auth.err_creds":        "Both 42 API Client UID and Client Secret are required.",
		"auth.err_creds_hint":   "Run 'intra auth login' to create a 42 API application and sign in.",
		"auth.err_timeout":      "Browser authorization timed out before completing login.",
		"auth.err_timeout_hint": "Re-run 'intra auth login' and click Authorize on 42 Intra within 3 minutes.",
		"auth.status.no_cfg":    "not configured (run 'intra auth login')",
		"auth.status.no_tok":    "not logged in (run 'intra auth login')",
		"auth.status.active":    "active",
		"auth.status.expired":   "expired (will refresh on next request)",
		"auth.logout.all":       "Removed saved tokens and application config.",
		"auth.logout.token":     "Logged out (saved OAuth tokens removed).",

		"root.short":                   "42 School Intra CLI & TUI",
		"root.long":                    "Manage your 42 School Intra profile, projects, Vogsphere repositories, evaluations, and slots from the terminal.",
		"root.flag.no_cache":           "Bypass local response cache",
		"root.flag.json":               "Output raw JSON where supported",
		"root.flag.debug":              "Show technical details when an error occurs",
		"root.auto_login":              "No active 42 Intra session found. Starting guided login...",
		"root.err.not_logged_in":       "You are not logged in to 42 Intra.",
		"root.err.run_login_hint":      "Run 'intra auth login' to connect your 42 account.",
		"root.err.session_expired":     "Your 42 Intra session has expired.",
		"root.err.not_configured":      "42 CLI is not configured yet.",
		"root.err.not_configured_hint": "Run 'intra auth login' to set up your 42 API application and sign in.",
		"root.err.tty_required":        "The interactive dashboard requires a terminal (TTY).",
		"root.err.tty_hint":            "Run 'intra dashboard' in an interactive terminal, or use CLI commands such as 'intra me' and 'intra project list'.",

		"cmd.dashboard.short":   "Launch the full-screen 42 Intra TUI dashboard",
		"cmd.auth.short":        "Authenticate and manage 42 Intra OAuth2 credentials",
		"cmd.auth.login.short":  "Log in to 42 Intra via OAuth2 browser flow",
		"cmd.auth.status.short": "Show current authentication and configuration status",
		"cmd.auth.logout.short": "Remove saved OAuth2 tokens",
		"cmd.me.short":          "Show your 42 Intra profile summary",
		"cmd.user.short":        "Show a 42 student profile summary by login",
		"cmd.search.short":      "Search 42 students by login prefix",
		"cmd.project.short":     "Manage 42 Intra projects, repositories, and subjects",
		"cmd.eval.short":        "View upcoming or past evaluations and clone peer repos",
		"cmd.slot.short":        "Manage your evaluation slots and check project availability",
		"cmd.event.short":       "Browse and register for 42 campus events",
		"cmd.cluster.short":     "View active students in your campus cluster map",
		"cmd.norm.short":        "Download and open the official 42 Norm PDF",
		"cmd.cache.short":       "Manage local API response cache",
		"cmd.lang.short":        "View or change the CLI & TUI display language",

		"lang.current":              "Current language: %s (%s)",
		"lang.available":            "Available languages: %s",
		"lang.updated":              "Language set to %s (%s).",
		"lang.err_unsupported":      "Unsupported language %q.",
		"lang.err_unsupported_hint": "Supported languages: en, tr, fr, es, pt",
		"lang.picker_title":         "Select display language",
		"lang.picker_hint":          "↑/↓ select  •  Enter save  •  Esc cancel",

		"tui.tab.profile":        "1 Profile",
		"tui.tab.projects":       "2 Projects",
		"tui.tab.evals":          "3 Evals & Slots",
		"tui.tab.events":         "4 Events",
		"tui.tab.short.profile":  "1 Prof",
		"tui.tab.short.projects": "2 Proj",
		"tui.tab.short.evals":    "3 Evals",
		"tui.tab.short.events":   "4 Ev",
		"tui.loading":            " loading...",
		"tui.footer.search":      "Type to filter  Enter: lock filter  Esc: clear search",
		"tui.footer.projects":    "1-4/Tab: tabs  ↑/↓: select  /: search  f: filter  o: Intra  r: refresh  ?: help  q: quit",
		"tui.footer.evals":       "1-4/Tab: tabs  ↑/↓: scroll  h: upcoming/history  o: Intra  r: refresh  ?: help  q: quit",
		"tui.footer.events":      "1-4/Tab: tabs  ↑/↓: select  Enter/Spc: register/cancel  /: search  o: Intra  r: refresh  q: quit",
		"tui.footer.default":     "1-4/Tab: tabs  o: open Intra  r: refresh  ?: help  q: quit",
	},
	"tr": {
		"wizard.title.first":              "42 Intra CLI Kurulumu",
		"wizard.title.reconfig":           "42 Intra Kimlik Bilgilerini Güncelle",
		"wizard.step_of":                  "Adım %d / %d",
		"wizard.step1.title":              "Dil seçiminizi yapın",
		"wizard.step1.subtitle":           "CLI, kurulum sihirbazı ve panel için geçerlidir. İstediğiniz zaman 'intra lang' ile değiştirebilirsiniz.",
		"wizard.step1.hint":               "↑/↓ seç  •  Enter devam et  •  Esc iptal",
		"wizard.step2.title":              "42 OAuth Uygulamanızı Oluşturun",
		"wizard.step2.title_reconfig":     "42 OAuth Uygulamanızı Açın",
		"wizard.step2.subtitle":           "Token'larınızın yerelde kalması ve rate limit paylaşılmaması için her öğrenci kendi uygulamasını kullanır.",
		"wizard.step2.subtitle_reconfig":  "Mevcut uygulamanızı seçip yenilenen Client Secret bilgisini kopyalayın.",
		"wizard.step2.url_label":          "OAuth Sayfası",
		"wizard.step2.name_label":         "Uygulama Adı",
		"wizard.step2.redirect_label":     "Redirect URI",
		"wizard.step2.btn_open":           "[o] Tarayıcıda Aç",
		"wizard.step2.btn_copy_name":      "[1] Adı Kopyala",
		"wizard.step2.btn_copy_redirect":  "[2] URI Kopyala",
		"wizard.step2.opened":             "✓ Tarayıcı açıldı",
		"wizard.step2.open_failed":        "! URL'yi elle açın (%s)",
		"wizard.step2.copied":             "✓ Kopyalandı!",
		"wizard.step2.copied_osc52":       "✓ Terminal panosuna gönderildi",
		"wizard.step2.copy_failed":        "! Kopyalanamadı — elle yazın",
		"wizard.step2.tip":                "İpucu: 42 Intra Client Secret'ı her ay yeniler. Token yenileme hata verirse 'intra auth login --reconfigure' çalıştırın.",
		"wizard.step2.hint":               "o tarayıcıyı aç  •  1/2 alanları kopyala  •  Enter ileri  •  ← geri  •  Esc iptal",
		"wizard.step2.hint_noback":        "o tarayıcıyı aç  •  1/2 alanları kopyala  •  Enter ileri  •  Esc iptal",
		"wizard.step3.title":              "Uygulama Bilgilerini Yapıştırın",
		"wizard.step3.subtitle":           "42 Intra'da Submit dedikten sonra UID ve Secret bilgilerini aşağıya yapıştırın (0600 izniyle yerelde saklanır).",
		"wizard.step3.uid_label":          "Client UID",
		"wizard.step3.secret_label":       "Client Secret",
		"wizard.step3.redirect_label":     "Redirect URI",
		"wizard.step3.uid_placeholder":    "Client UID değerini yapıştırın...",
		"wizard.step3.secret_placeholder": "Client Secret değerini yapıştırın...",
		"wizard.step3.keep_hint":          "(mevcut değeri korumak için boş bırakın)",
		"wizard.step3.err_required":       "Hem Client UID hem de Client Secret gereklidir.",
		"wizard.step3.hint":               "Tab/↑/↓ alan değiştir  •  Yapıştır (Cmd/Ctrl+V)  •  Enter devam  •  ← geri  •  Esc iptal",
		"wizard.canceled":                 "Kurulum iptal edildi. Hazır olduğunuzda 'intra auth login' çalıştırabilirsiniz.",

		"auth.saved_config":     "Ayarlar %s konumuna kaydedildi",
		"auth.authorizing":      "Yetkilendirme için tarayıcıda 42 Intra açılıyor...",
		"auth.logged_in":        "%s (%s) olarak giriş yapıldı",
		"auth.logged_in_no_me":  "Giriş yapıldı ve token %s konumuna kaydedildi (/v2/me alınamadı: %v)",
		"auth.err_creds":        "Hem 42 API Client UID hem de Client Secret gereklidir.",
		"auth.err_creds_hint":   "42 API uygulaması oluşturup giriş yapmak için 'intra auth login' çalıştırın.",
		"auth.err_timeout":      "Tarayıcı yetkilendirmesi zaman aşımına uğradı.",
		"auth.err_timeout_hint": "'intra auth login' komutunu tekrar çalıştırıp 3 dakika içinde 42 Intra'da onaylayın.",
		"auth.status.no_cfg":    "yapılandırılmadı ('intra auth login' çalıştırın)",
		"auth.status.no_tok":    "oturum açılmadı ('intra auth login' çalıştırın)",
		"auth.status.active":    "aktif",
		"auth.status.expired":   "süresi doldu (sonraki istekte yenilenecek)",
		"auth.logout.all":       "Kayıtlı token'lar ve uygulama ayarları silindi.",
		"auth.logout.token":     "Çıkış yapıldı (kayıtlı OAuth token'ları silindi).",

		"root.short":                   "42 Okul Intra CLI & TUI",
		"root.long":                    "42 Intra profilinizi, projelerinizi, Vogsphere depolarınızı, değerlendirmelerinizi ve slotlarınızı terminalden yönetin.",
		"root.flag.no_cache":           "Yerel yanıt önbelleğini atla",
		"root.flag.json":               "Desteklenen komutlarda ham JSON çıktısı ver",
		"root.flag.debug":              "Hata oluştuğunda teknik ayrıntıları göster",
		"root.auto_login":              "Aktif 42 Intra oturumu bulunamadı. Rehberli giriş başlatılıyor...",
		"root.err.not_logged_in":       "42 Intra oturumunuz açık değil.",
		"root.err.run_login_hint":      "42 hesabınızı bağlamak için 'intra auth login' çalıştırın.",
		"root.err.session_expired":     "42 Intra oturumunuzun süresi doldu.",
		"root.err.not_configured":      "42 CLI henüz yapılandırılmadı.",
		"root.err.not_configured_hint": "42 API uygulamanızı kurup giriş yapmak için 'intra auth login' çalıştırın.",
		"root.err.tty_required":        "Etkileşimli panel için bir terminal (TTY) gerekir.",
		"root.err.tty_hint":            "Etkileşimli bir terminalde 'intra dashboard' çalıştırın veya 'intra me', 'intra project list' gibi CLI komutlarını kullanın.",

		"cmd.dashboard.short":   "Tam ekran 42 Intra TUI panelini başlat",
		"cmd.auth.short":        "42 Intra OAuth2 kimlik bilgilerini yönet ve giriş yap",
		"cmd.auth.login.short":  "OAuth2 tarayıcı akışıyla 42 Intra'ya giriş yap",
		"cmd.auth.status.short": "Mevcut oturum ve yapılandırma durumunu göster",
		"cmd.auth.logout.short": "Kayıtlı OAuth2 token'larını sil",
		"cmd.me.short":          "42 Intra profil özetini göster",
		"cmd.user.short":        "Login adına göre bir 42 öğrencisinin profil özetini göster",
		"cmd.search.short":      "Login ön ekine göre 42 öğrencilerini ara",
		"cmd.project.short":     "42 Intra projelerini, depolarını ve subject'lerini yönet",
		"cmd.eval.short":        "Yaklaşan veya geçmiş değerlendirmeleri gör ve depoları klonla",
		"cmd.slot.short":        "Değerlendirme slotlarını yönet ve proje uygunluğunu kontrol et",
		"cmd.event.short":       "42 kampüs etkinliklerini görüntüle ve kayıt ol",
		"cmd.cluster.short":     "Kampüs cluster haritasında aktif öğrencileri görüntüle",
		"cmd.norm.short":        "Resmi 42 Norm PDF dosyasını indir ve aç",
		"cmd.cache.short":       "Yerel API yanıt önbelleğini yönet",
		"cmd.lang.short":        "CLI ve TUI görüntüleme dilini görüntüle veya değiştir",

		"lang.current":              "Mevcut dil: %s (%s)",
		"lang.available":            "Desteklenen diller: %s",
		"lang.updated":              "Dil %s (%s) olarak ayarlandı.",
		"lang.err_unsupported":      "Desteklenmeyen dil: %q.",
		"lang.err_unsupported_hint": "Desteklenen diller: en, tr, fr, es, pt",
		"lang.picker_title":         "Görüntüleme dilini seçin",
		"lang.picker_hint":          "↑/↓ seç  •  Enter kaydet  •  Esc iptal",

		"tui.tab.profile":        "1 Profil",
		"tui.tab.projects":       "2 Projeler",
		"tui.tab.evals":          "3 Değ. & Slot",
		"tui.tab.events":         "4 Etkinlikler",
		"tui.tab.short.profile":  "1 Prof",
		"tui.tab.short.projects": "2 Proj",
		"tui.tab.short.evals":    "3 Değ",
		"tui.tab.short.events":   "4 Etk",
		"tui.loading":            " yükleniyor...",
		"tui.footer.search":      "Filtrelemek için yazın  Enter: kilitle  Esc: aramayı temizle",
		"tui.footer.projects":    "1-4/Tab: sekmeler  ↑/↓: seç  /: ara  f: filtre  o: Intra  r: yenile  ?: yardım  q: çıkış",
		"tui.footer.evals":       "1-4/Tab: sekmeler  ↑/↓: kaydır  h: yaklaşan/geçmiş  o: Intra  r: yenile  ?: yardım  q: çıkış",
		"tui.footer.events":      "1-4/Tab: sekmeler  ↑/↓: seç  Enter/Boşluk: kayıt/iptal  /: ara  o: Intra  r: yenile  q: çıkış",
		"tui.footer.default":     "1-4/Tab: sekmeler  o: Intra'da aç  r: yenile  ?: yardım  q: çıkış",
	},
	"fr": {
		"wizard.title.first":              "Configuration 42 Intra CLI",
		"wizard.title.reconfig":           "Mettre à jour les identifiants 42 Intra",
		"wizard.step_of":                  "Étape %d sur %d",
		"wizard.step1.title":              "Choisissez votre langue",
		"wizard.step1.subtitle":           "S'applique au CLI, à l'assistant et au tableau de bord. Modifiable à tout moment via 'intra lang'.",
		"wizard.step1.hint":               "↑/↓ choisir  •  Entrée continuer  •  Échap annuler",
		"wizard.step2.title":              "Créez votre application OAuth 42",
		"wizard.step2.title_reconfig":     "Ouvrez votre application OAuth 42",
		"wizard.step2.subtitle":           "Chaque étudiant utilise sa propre app afin de garder ses jetons locaux et son propre quota.",
		"wizard.step2.subtitle_reconfig":  "Sélectionnez votre app existante et copiez le nouveau Client Secret.",
		"wizard.step2.url_label":          "Page OAuth",
		"wizard.step2.name_label":         "Nom de l'app",
		"wizard.step2.redirect_label":     "Redirect URI",
		"wizard.step2.btn_open":           "[o] Ouvrir le navigateur",
		"wizard.step2.btn_copy_name":      "[1] Copier le nom",
		"wizard.step2.btn_copy_redirect":  "[2] Copier l'URI",
		"wizard.step2.opened":             "✓ Navigateur ouvert",
		"wizard.step2.open_failed":        "! Ouvrez l'URL manuellement (%s)",
		"wizard.step2.copied":             "✓ Copié !",
		"wizard.step2.copied_osc52":       "✓ Envoyé au presse-papiers du terminal",
		"wizard.step2.copy_failed":        "! Échec de copie — saisissez manuellement",
		"wizard.step2.tip":                "Astuce : 42 Intra renouvelle le Client Secret chaque mois. Lancez 'intra auth login --reconfigure' si besoin.",
		"wizard.step2.hint":               "o ouvrir navigateur  •  1/2 copier  •  Entrée suivant  •  ← retour  •  Échap annuler",
		"wizard.step2.hint_noback":        "o ouvrir navigateur  •  1/2 copier  •  Entrée suivant  •  Échap annuler",
		"wizard.step3.title":              "Collez les identifiants de l'application",
		"wizard.step3.subtitle":           "Après avoir cliqué sur Submit sur 42 Intra, collez l'UID et le Secret ci-dessous (enregistrés en 0600).",
		"wizard.step3.uid_label":          "Client UID",
		"wizard.step3.secret_label":       "Client Secret",
		"wizard.step3.redirect_label":     "Redirect URI",
		"wizard.step3.uid_placeholder":    "collez le Client UID ici...",
		"wizard.step3.secret_placeholder": "collez le Client Secret ici...",
		"wizard.step3.keep_hint":          "(laissez vide pour conserver l'actuel)",
		"wizard.step3.err_required":       "Le Client UID et le Client Secret sont tous deux requis.",
		"wizard.step3.hint":               "Tab/↑/↓ changer de champ  •  Coller (Cmd/Ctrl+V)  •  Entrée valider  •  ← retour  •  Échap annuler",
		"wizard.canceled":                 "Configuration annulée. Lancez 'intra auth login' quand vous serez prêt.",

		"auth.saved_config":     "Configuration enregistrée dans %s",
		"auth.authorizing":      "Ouverture de 42 Intra dans votre navigateur pour l'autorisation...",
		"auth.logged_in":        "Connecté en tant que %s (%s)",
		"auth.logged_in_no_me":  "Connecté et jeton enregistré dans %s (impossible de récupérer /v2/me : %v)",
		"auth.err_creds":        "Le Client UID et le Client Secret 42 API sont requis.",
		"auth.err_creds_hint":   "Lancez 'intra auth login' pour créer une application 42 API et vous connecter.",
		"auth.err_timeout":      "L'autorisation dans le navigateur a expiré.",
		"auth.err_timeout_hint": "Relancez 'intra auth login' et cliquez sur Authorize dans les 3 minutes.",
		"auth.status.no_cfg":    "non configuré (lancez 'intra auth login')",
		"auth.status.no_tok":    "non connecté (lancez 'intra auth login')",
		"auth.status.active":    "actif",
		"auth.status.expired":   "expiré (sera renouvelé à la prochaine requête)",
		"auth.logout.all":       "Jetons et configuration de l'application supprimés.",
		"auth.logout.token":     "Déconnecté (jetons OAuth supprimés).",

		"root.short":                   "CLI & TUI Intra 42",
		"root.long":                    "Gérez votre profil 42 Intra, projets, dépôts Vogsphere, évaluations et créneaux depuis le terminal.",
		"root.flag.no_cache":           "Ignorer le cache local",
		"root.flag.json":               "Afficher le JSON brut si disponible",
		"root.flag.debug":              "Afficher les détails techniques en cas d'erreur",
		"root.auto_login":              "Aucune session 42 Intra active. Démarrage de la connexion guidée...",
		"root.err.not_logged_in":       "Vous n'êtes pas connecté à 42 Intra.",
		"root.err.run_login_hint":      "Lancez 'intra auth login' pour connecter votre compte 42.",
		"root.err.session_expired":     "Votre session 42 Intra a expiré.",
		"root.err.not_configured":      "42 CLI n'est pas encore configuré.",
		"root.err.not_configured_hint": "Lancez 'intra auth login' pour configurer votre application 42 API et vous connecter.",
		"root.err.tty_required":        "Le tableau de bord interactif nécessite un terminal (TTY).",
		"root.err.tty_hint":            "Lancez 'intra dashboard' dans un terminal interactif, ou utilisez 'intra me' et 'intra project list'.",

		"cmd.dashboard.short":   "Lancer le tableau de bord TUI 42 Intra",
		"cmd.auth.short":        "S'authentifier et gérer les identifiants OAuth2 42 Intra",
		"cmd.auth.login.short":  "Se connecter à 42 Intra via OAuth2",
		"cmd.auth.status.short": "Afficher l'état d'authentification et de configuration",
		"cmd.auth.logout.short": "Supprimer les jetons OAuth2 enregistrés",
		"cmd.me.short":          "Afficher le résumé de votre profil 42 Intra",
		"cmd.user.short":        "Afficher le profil d'un étudiant 42 par login",
		"cmd.search.short":      "Rechercher des étudiants 42 par préfixe de login",
		"cmd.project.short":     "Gérer les projets, dépôts Vogsphere et sujets 42 Intra",
		"cmd.eval.short":        "Voir les évaluations et cloner les dépôts des pairs",
		"cmd.slot.short":        "Gérer vos créneaux d'évaluation et disponibilités",
		"cmd.event.short":       "Parcourir et s'inscrire aux événements du campus 42",
		"cmd.cluster.short":     "Voir les étudiants actifs sur la carte des clusters du campus",
		"cmd.norm.short":        "Télécharger et ouvrir le PDF officiel de la Norme 42",
		"cmd.cache.short":       "Gérer le cache local des réponses API",
		"cmd.lang.short":        "Afficher ou changer la langue du CLI & TUI",

		"lang.current":              "Langue actuelle : %s (%s)",
		"lang.available":            "Langues disponibles : %s",
		"lang.updated":              "Langue définie sur %s (%s).",
		"lang.err_unsupported":      "Langue non prise en charge : %q.",
		"lang.err_unsupported_hint": "Langues prises en charge : en, tr, fr, es, pt",
		"lang.picker_title":         "Sélectionnez la langue d'affichage",
		"lang.picker_hint":          "↑/↓ choisir  •  Entrée enregistrer  •  Échap annuler",

		"tui.tab.profile":        "1 Profil",
		"tui.tab.projects":       "2 Projets",
		"tui.tab.evals":          "3 Évals & Slots",
		"tui.tab.events":         "4 Événements",
		"tui.tab.short.profile":  "1 Prof",
		"tui.tab.short.projects": "2 Proj",
		"tui.tab.short.evals":    "3 Éval",
		"tui.tab.short.events":   "4 Évén",
		"tui.loading":            " chargement...",
		"tui.footer.search":      "Tapez pour filtrer  Entrée: verrouiller  Échap: effacer",
		"tui.footer.projects":    "1-4/Tab: onglets  ↑/↓: choisir  /: chercher  f: filtre  o: Intra  r: rafraîchir  ?: aide  q: quitter",
		"tui.footer.evals":       "1-4/Tab: onglets  ↑/↓: défiler  h: à venir/passées  o: Intra  r: rafraîchir  ?: aide  q: quitter",
		"tui.footer.events":      "1-4/Tab: onglets  ↑/↓: choisir  Entrée/Esp: inscrire/annuler  /: chercher  o: Intra  r: rafraîchir  q: quitter",
		"tui.footer.default":     "1-4/Tab: onglets  o: ouvrir Intra  r: rafraîchir  ?: aide  q: quitter",
	},
	"es": {
		"wizard.title.first":              "Configuración de 42 Intra CLI",
		"wizard.title.reconfig":           "Actualizar credenciales de 42 Intra",
		"wizard.step_of":                  "Paso %d de %d",
		"wizard.step1.title":              "Elige tu idioma",
		"wizard.step1.subtitle":           "Se aplica al CLI, asistente y panel. Cámbialo cuando quieras con 'intra lang'.",
		"wizard.step1.hint":               "↑/↓ elegir  •  Enter continuar  •  Esc cancelar",
		"wizard.step2.title":              "Crea tu aplicación OAuth de 42",
		"wizard.step2.title_reconfig":     "Abre tu aplicación OAuth de 42",
		"wizard.step2.subtitle":           "Cada estudiante usa su propia app para mantener sus tokens locales y no compartir límites de uso.",
		"wizard.step2.subtitle_reconfig":  "Selecciona tu app existente y copia el nuevo Client Secret.",
		"wizard.step2.url_label":          "Página OAuth",
		"wizard.step2.name_label":         "Nombre",
		"wizard.step2.redirect_label":     "Redirect URI",
		"wizard.step2.btn_open":           "[o] Abrir navegador",
		"wizard.step2.btn_copy_name":      "[1] Copiar nombre",
		"wizard.step2.btn_copy_redirect":  "[2] Copiar URI",
		"wizard.step2.opened":             "✓ Navegador abierto",
		"wizard.step2.open_failed":        "! Abre la URL manualmente (%s)",
		"wizard.step2.copied":             "✓ ¡Copiado!",
		"wizard.step2.copied_osc52":       "✓ Enviado al portapapeles",
		"wizard.step2.copy_failed":        "! Error al copiar — escribe manualmente",
		"wizard.step2.tip":                "Consejo: 42 Intra rota el Client Secret cada mes. Ejecuta 'intra auth login --reconfigure' si falla.",
		"wizard.step2.hint":               "o abrir navegador  •  1/2 copiar campos  •  Enter siguiente  •  ← atrás  •  Esc cancelar",
		"wizard.step2.hint_noback":        "o abrir navegador  •  1/2 copiar campos  •  Enter siguiente  •  Esc cancelar",
		"wizard.step3.title":              "Pega las credenciales de la app",
		"wizard.step3.subtitle":           "Tras pulsar Submit en 42 Intra, pega abajo tu UID y Secret (se guardan con permisos 0600).",
		"wizard.step3.uid_label":          "Client UID",
		"wizard.step3.secret_label":       "Client Secret",
		"wizard.step3.redirect_label":     "Redirect URI",
		"wizard.step3.uid_placeholder":    "pega el Client UID aquí...",
		"wizard.step3.secret_placeholder": "pega el Client Secret aquí...",
		"wizard.step3.keep_hint":          "(deja vacío para conservar el actual)",
		"wizard.step3.err_required":       "Se requieren tanto Client UID como Client Secret.",
		"wizard.step3.hint":               "Tab/↑/↓ cambiar campo  •  Pegar (Cmd/Ctrl+V)  •  Enter continuar  •  ← atrás  •  Esc cancelar",
		"wizard.canceled":                 "Configuración cancelada. Ejecuta 'intra auth login' cuando quieras.",

		"auth.saved_config":     "Configuración guardada en %s",
		"auth.authorizing":      "Abriendo 42 Intra en tu navegador para autorizar...",
		"auth.logged_in":        "Sesión iniciada como %s (%s)",
		"auth.logged_in_no_me":  "Sesión iniciada y token guardado en %s (no se pudo obtener /v2/me: %v)",
		"auth.err_creds":        "Se requieren Client UID y Client Secret de la API de 42.",
		"auth.err_creds_hint":   "Ejecuta 'intra auth login' para crear una app 42 API e iniciar sesión.",
		"auth.err_timeout":      "La autorización en el navegador expiró.",
		"auth.err_timeout_hint": "Vuelve a ejecutar 'intra auth login' y autoriza en 42 Intra en menos de 3 minutos.",
		"auth.status.no_cfg":    "sin configurar (ejecuta 'intra auth login')",
		"auth.status.no_tok":    "sin sesión (ejecuta 'intra auth login')",
		"auth.status.active":    "activa",
		"auth.status.expired":   "expirada (se renovará en la siguiente petición)",
		"auth.logout.all":       "Tokens guardados y configuración eliminados.",
		"auth.logout.token":     "Sesión cerrada (tokens OAuth eliminados).",

		"root.short":                   "CLI y TUI de Intra 42",
		"root.long":                    "Gestiona tu perfil de 42 Intra, proyectos, repositorios Vogsphere, evaluaciones y slots desde la terminal.",
		"root.flag.no_cache":           "Omitir caché local",
		"root.flag.json":               "Mostrar JSON sin formato cuando sea compatible",
		"root.flag.debug":              "Mostrar detalles técnicos si ocurre un error",
		"root.auto_login":              "No se encontró sesión activa de 42 Intra. Iniciando acceso guiado...",
		"root.err.not_logged_in":       "No has iniciado sesión en 42 Intra.",
		"root.err.run_login_hint":      "Ejecuta 'intra auth login' para conectar tu cuenta 42.",
		"root.err.session_expired":     "Tu sesión de 42 Intra ha expirado.",
		"root.err.not_configured":      "42 CLI aún no está configurado.",
		"root.err.not_configured_hint": "Ejecuta 'intra auth login' para configurar tu aplicación 42 API e iniciar sesión.",
		"root.err.tty_required":        "El panel interactivo requiere una terminal (TTY).",
		"root.err.tty_hint":            "Ejecuta 'intra dashboard' en una terminal interactiva, o usa comandos como 'intra me' y 'intra project list'.",

		"cmd.dashboard.short":   "Iniciar el panel TUI a pantalla completa",
		"cmd.auth.short":        "Autenticar y gestionar credenciales OAuth2 de 42 Intra",
		"cmd.auth.login.short":  "Iniciar sesión en 42 Intra mediante OAuth2",
		"cmd.auth.status.short": "Mostrar el estado actual de autenticación y configuración",
		"cmd.auth.logout.short": "Eliminar los tokens OAuth2 guardados",
		"cmd.me.short":          "Mostrar el resumen de tu perfil de 42 Intra",
		"cmd.user.short":        "Mostrar el perfil de un estudiante 42 por su login",
		"cmd.search.short":      "Buscar estudiantes 42 por prefijo de login",
		"cmd.project.short":     "Gestionar proyectos, repositorios y subjects de 42 Intra",
		"cmd.eval.short":        "Ver evaluaciones y clonar repositorios de compañeros",
		"cmd.slot.short":        "Gestionar tus slots de evaluación y disponibilidad",
		"cmd.event.short":       "Explorar e inscribirse en eventos del campus 42",
		"cmd.cluster.short":     "Ver estudiantes activos en el mapa de clusters del campus",
		"cmd.norm.short":        "Descargar y abrir el PDF oficial de la Norma 42",
		"cmd.cache.short":       "Gestionar la caché local de respuestas API",
		"cmd.lang.short":        "Ver o cambiar el idioma del CLI y TUI",

		"lang.current":              "Idioma actual: %s (%s)",
		"lang.available":            "Idiomas disponibles: %s",
		"lang.updated":              "Idioma cambiado a %s (%s).",
		"lang.err_unsupported":      "Idioma no compatible: %q.",
		"lang.err_unsupported_hint": "Idiomas compatibles: en, tr, fr, es, pt",
		"lang.picker_title":         "Selecciona el idioma",
		"lang.picker_hint":          "↑/↓ elegir  •  Enter guardar  •  Esc cancelar",

		"tui.tab.profile":        "1 Perfil",
		"tui.tab.projects":       "2 Proyectos",
		"tui.tab.evals":          "3 Eval. y Slots",
		"tui.tab.events":         "4 Eventos",
		"tui.tab.short.profile":  "1 Perf",
		"tui.tab.short.projects": "2 Proy",
		"tui.tab.short.evals":    "3 Eval",
		"tui.tab.short.events":   "4 Even",
		"tui.loading":            " cargando...",
		"tui.footer.search":      "Escribe para filtrar  Enter: fijar  Esc: limpiar",
		"tui.footer.projects":    "1-4/Tab: pestañas  ↑/↓: elegir  /: buscar  f: filtro  o: Intra  r: actualizar  ?: ayuda  q: salir",
		"tui.footer.evals":       "1-4/Tab: pestañas  ↑/↓: desplazar  h: próximas/historial  o: Intra  r: actualizar  ?: ayuda  q: salir",
		"tui.footer.events":      "1-4/Tab: pestañas  ↑/↓: elegir  Enter/Esp: inscribir/cancelar  /: buscar  o: Intra  r: actualizar  q: salir",
		"tui.footer.default":     "1-4/Tab: pestañas  o: abrir Intra  r: actualizar  ?: ayuda  q: salir",
	},
	"pt": {
		"wizard.title.first":              "Configuração do 42 Intra CLI",
		"wizard.title.reconfig":           "Atualizar credenciais da 42 Intra",
		"wizard.step_of":                  "Etapa %d de %d",
		"wizard.step1.title":              "Escolha seu idioma",
		"wizard.step1.subtitle":           "Aplica-se ao CLI, assistente e painel. Altere quando quiser com 'intra lang'.",
		"wizard.step1.hint":               "↑/↓ escolher  •  Enter continuar  •  Esc cancelar",
		"wizard.step2.title":              "Crie seu app OAuth da 42",
		"wizard.step2.title_reconfig":     "Abra seu app OAuth da 42",
		"wizard.step2.subtitle":           "Cada estudante usa seu próprio app para manter tokens locais e evitar limites compartilhados.",
		"wizard.step2.subtitle_reconfig":  "Selecione seu app existente e copie o novo Client Secret.",
		"wizard.step2.url_label":          "Página OAuth",
		"wizard.step2.name_label":         "Nome do App",
		"wizard.step2.redirect_label":     "Redirect URI",
		"wizard.step2.btn_open":           "[o] Abrir navegador",
		"wizard.step2.btn_copy_name":      "[1] Copiar nome",
		"wizard.step2.btn_copy_redirect":  "[2] Copiar URI",
		"wizard.step2.opened":             "✓ Navegador aberto",
		"wizard.step2.open_failed":        "! Abra a URL manualmente (%s)",
		"wizard.step2.copied":             "✓ Copiado!",
		"wizard.step2.copied_osc52":       "✓ Enviado para a área de transferência",
		"wizard.step2.copy_failed":        "! Falha ao copiar — digite manualmente",
		"wizard.step2.tip":                "Dica: a 42 Intra renova o Client Secret mensalmente. Execute 'intra auth login --reconfigure' se falhar.",
		"wizard.step2.hint":               "o abrir navegador  •  1/2 copiar campos  •  Enter avançar  •  ← voltar  •  Esc cancelar",
		"wizard.step2.hint_noback":        "o abrir navegador  •  1/2 copiar campos  •  Enter avançar  •  Esc cancelar",
		"wizard.step3.title":              "Cole as credenciais do aplicativo",
		"wizard.step3.subtitle":           "Após clicar em Submit na 42 Intra, cole o UID e o Secret abaixo (salvos localmente em 0600).",
		"wizard.step3.uid_label":          "Client UID",
		"wizard.step3.secret_label":       "Client Secret",
		"wizard.step3.redirect_label":     "Redirect URI",
		"wizard.step3.uid_placeholder":    "cole o Client UID aqui...",
		"wizard.step3.secret_placeholder": "cole o Client Secret aqui...",
		"wizard.step3.keep_hint":          "(deixe em branco para manter o atual)",
		"wizard.step3.err_required":       "Client UID e Client Secret são obrigatórios.",
		"wizard.step3.hint":               "Tab/↑/↓ trocar campo  •  Colar (Cmd/Ctrl+V)  •  Enter continuar  •  ← voltar  •  Esc cancelar",
		"wizard.canceled":                 "Configuração cancelada. Execute 'intra auth login' quando estiver pronto.",

		"auth.saved_config":     "Configuração salva em %s",
		"auth.authorizing":      "Abrindo a 42 Intra no navegador para autorizar...",
		"auth.logged_in":        "Conectado como %s (%s)",
		"auth.logged_in_no_me":  "Conectado e token salvo em %s (não foi possível obter /v2/me: %v)",
		"auth.err_creds":        "Client UID e Client Secret da API 42 são obrigatórios.",
		"auth.err_creds_hint":   "Execute 'intra auth login' para criar um app na API 42 e entrar.",
		"auth.err_timeout":      "A autorização no navegador expirou.",
		"auth.err_timeout_hint": "Execute 'intra auth login' novamente e autorize na 42 Intra em até 3 minutos.",
		"auth.status.no_cfg":    "não configurado (execute 'intra auth login')",
		"auth.status.no_tok":    "não conectado (execute 'intra auth login')",
		"auth.status.active":    "ativo",
		"auth.status.expired":   "expirado (será renovado na próxima requisição)",
		"auth.logout.all":       "Tokens e configuração do aplicativo removidos.",
		"auth.logout.token":     "Desconectado (tokens OAuth removidos).",

		"root.short":                   "CLI & TUI da Intra 42",
		"root.long":                    "Gerencie seu perfil da 42 Intra, projetos, repositórios Vogsphere, avaliações e slots pelo terminal.",
		"root.flag.no_cache":           "Ignorar cache local",
		"root.flag.json":               "Saída em JSON bruto quando suportado",
		"root.flag.debug":              "Mostrar detalhes técnicos ao ocorrer erro",
		"root.auto_login":              "Nenhuma sessão ativa da 42 Intra encontrada. Iniciando login guiado...",
		"root.err.not_logged_in":       "Você não está conectado à 42 Intra.",
		"root.err.run_login_hint":      "Execute 'intra auth login' para conectar sua conta 42.",
		"root.err.session_expired":     "Sua sessão da 42 Intra expirou.",
		"root.err.not_configured":      "O 42 CLI ainda não está configurado.",
		"root.err.not_configured_hint": "Execute 'intra auth login' para configurar seu app 42 API e entrar.",
		"root.err.tty_required":        "O painel interativo requer um terminal (TTY).",
		"root.err.tty_hint":            "Execute 'intra dashboard' em um terminal interativo, ou use comandos como 'intra me' e 'intra project list'.",

		"cmd.dashboard.short":   "Iniciar o painel TUI em tela cheia",
		"cmd.auth.short":        "Autenticar e gerenciar credenciais OAuth2 da 42 Intra",
		"cmd.auth.login.short":  "Entrar na 42 Intra via OAuth2 no navegador",
		"cmd.auth.status.short": "Mostrar o status atual de autenticação e configuração",
		"cmd.auth.logout.short": "Remover tokens OAuth2 salvos",
		"cmd.me.short":          "Mostrar o resumo do seu perfil da 42 Intra",
		"cmd.user.short":        "Mostrar o perfil de um estudante 42 pelo login",
		"cmd.search.short":      "Buscar estudantes 42 por prefixo de login",
		"cmd.project.short":     "Gerenciar projetos, repositórios e subjects da 42 Intra",
		"cmd.eval.short":        "Ver avaliações e clonar repositórios de colegas",
		"cmd.slot.short":        "Gerenciar seus slots de avaliação e disponibilidade",
		"cmd.event.short":       "Explorar e se inscrever em eventos do campus 42",
		"cmd.cluster.short":     "Ver estudantes ativos no mapa de clusters do campus",
		"cmd.norm.short":        "Baixar e abrir o PDF oficial da Norma 42",
		"cmd.cache.short":       "Gerenciar o cache local de respostas da API",
		"cmd.lang.short":        "Ver ou alterar o idioma do CLI e TUI",

		"lang.current":              "Idioma atual: %s (%s)",
		"lang.available":            "Idiomas disponíveis: %s",
		"lang.updated":              "Idioma definido para %s (%s).",
		"lang.err_unsupported":      "Idioma não suportado: %q.",
		"lang.err_unsupported_hint": "Idiomas suportados: en, tr, fr, es, pt",
		"lang.picker_title":         "Selecione o idioma",
		"lang.picker_hint":          "↑/↓ escolher  •  Enter salvar  •  Esc cancelar",

		"tui.tab.profile":        "1 Perfil",
		"tui.tab.projects":       "2 Projetos",
		"tui.tab.evals":          "3 Aval. & Slots",
		"tui.tab.events":         "4 Eventos",
		"tui.tab.short.profile":  "1 Perf",
		"tui.tab.short.projects": "2 Proj",
		"tui.tab.short.evals":    "3 Aval",
		"tui.tab.short.events":   "4 Even",
		"tui.loading":            " carregando...",
		"tui.footer.search":      "Digite para filtrar  Enter: fixar  Esc: limpar",
		"tui.footer.projects":    "1-4/Tab: abas  ↑/↓: selecionar  /: buscar  f: filtro  o: Intra  r: atualizar  ?: ajuda  q: sair",
		"tui.footer.evals":       "1-4/Tab: abas  ↑/↓: rolar  h: próximas/histórico  o: Intra  r: atualizar  ?: ajuda  q: sair",
		"tui.footer.events":      "1-4/Tab: abas  ↑/↓: selecionar  Enter/Esp: inscrever/cancelar  /: buscar  o: Intra  r: atualizar  q: sair",
		"tui.footer.default":     "1-4/Tab: abas  o: abrir Intra  r: atualizar  ?: ajuda  q: sair",
	},
}
