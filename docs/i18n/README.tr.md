[English](../../README.md) | **Türkçe** | [Français](./README.fr.md) | [Español](./README.es.md) | [Português](./README.pt.md)

# 42-cli

`42-cli`, **42 Okulu Intra** deneyimini `intra` komutuyla terminalinize taşır. `gh` aracından ilham alarak hızlı CLI komutlarını tam ekran bir ASCII/TUI dashboard ile birleştirir; böylece tarayıcıyı beklemeden profilinizi görüntüleyebilir, kampüs projelerinizi yönetebilir, değerlendirme slotu açıp kapatabilir, Vogsphere repolarını klonlayabilir ve etkinliklere katılabilirsiniz.

> **Not:** `42-cli`, öğrenciler tarafından geliştirilen resmi olmayan (unofficial) bir topluluk aracıdır; 42 Okulu ile resmi bir bağı yoktur.

## Özellikler

- **Tam Ekran TUI Dashboard (`intra` / `intra dashboard`):** Şeffaf terminallerle uyumlu adaptif renklere sahip 4 sekmeli arayüz; ASCII `42` profil kartı, **ASCII logtime ısı haritası**, proje tarayıcısı, değerlendirme & slot ekranı ve kampüs etkinlik kaydı.
- **Kampüs & Holy Graph Halkası Desteği (`intra project`):** Dünyadaki tüm 42 kampüsleri için `42next` ve klasik `42cursus` müfredatlarını ayırır, mevcut Holy Graph halkanıza göre kayıt olunabilecek projeleri filtreler, argümansız kullanımda ok tuşlu seçim menüsü açar, Vogsphere repolarını güvenle klonlar ve kayıt engellerini anlaşılır biçimde açıklar.
- **Görsel Slot Takvimi & Hızlı Kısayollar (`intra slot`):** 7 günlük 15 dakikalık interaktif takvim (`1` ile 1 saat, `2` ile 2 saat, `Space` ile 15 dk aç/kapa) ve `intra slot open 14:00-16:00`, `intra slot open +1h 2h`, `intra slot close --all` gibi kısa komutlar.
- **Akran Değerlendirmeleri (`intra eval`):** Yaklaşan ve geçmiş değerlendirmeleri puan, flag ve yorumlarla listeler; peer repolarını tek komutla klonlar.
- **Kampüs Etkinlikleri (`intra event`):** Cursus filtreli kampüs etkinliklerini, kontenjan durumunu görüntüler; doğrudan terminalden kayıt olur veya kaydı iptal eder.
- **Etkileşimli Kampüs Cluster Haritası (`intra cluster`):** Kampüsünüzdeki aktif öğrencileri masa ID, login, ad soyad ve oturum süresiyle dinamik ızgarada gösterir; terminale otomatik sığar (`z` ile zoom), canlı yenileme (`r`), öğrenci detay kartı (`Enter`), tarayıcıda Intra profil açma (`o`) ve `--plain` statik çıktı destekler.
- **Grup Projesi Takım Arkadaşı Bulucu (`intra peers`):** Kampüsünüzde aynı grup projesine kayıtlı olup takım arayan veya açık takımı olan öğrencileri (cluster'da aktif olanlar en üstte olacak şekilde) etkileşimli listede gösterir; `Enter` ile profil kartını, `o` ile Intra sayfasını açar.
- **Öğrenci Arama & 42 Norm (`intra search`, `intra user`, `intra norm`):** Öğrencileri login ön ekine göre (global veya kendi kampüsünde) arar; resmi 42 Norm PDF'ini ve proje subject'lerini indirip önbelleğe alır.
- **42 Okul Bilgisayarlarına Uygun (`sudo` Gerektirmez):** `CGO_ENABLED=0` statik binary olarak `~/.local/bin/intra` konumuna kurulur; Intra'nın `2 req/s` sınırının altında `1.5 req/s` hız sınırı uygular, yanıtları `~/.cache/42-cli/` içinde önbelleğe alır ve OAuth2 token'larını `~/.config/42-cli/` altında `0600` izniyle saklar.

## Kurulum (`sudo` Gerektirmez)

### Hazır Binary Kurulumu (42 Okul Bilgisayarları İçin Önerilen)

Go derleyicisi veya `sudo` yetkisi gerektirmez — Linux/macOS (`amd64`/`arm64`) için SHA256 doğrulamalı küçük (~10 MB) statik binary'yi indirip `~/.local/bin/intra` konumuna kurar:

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

`~/.local/bin` dizininin `PATH` içinde olduğundan emin olun (`~/.zshrc` veya `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### Kaynaktan Kurulum

```bash
git clone https://github.com/emreakdik/42-cli.git
cd 42-cli
make install
```

Bu komut statik binary derler ve `~/.local/bin/intra` dizinine kurar (özel dizin için: `INSTALL_DIR=/ozel/yol make install`). Sistemde Go kurulu değilse `make install` otomatik olarak hazır sürüm binary'sini indirir.

### Go ile Kurulum

```bash
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

`$(go env GOPATH)/bin` dizininin `PATH` içinde olduğundan emin olun.

## Hızlı Başlangıç (42 Intra OAuth2 Kurulumu)

1. [42 Intra OAuth Applications](https://profile.intra.42.fr/oauth/applications) sayfasından yeni bir uygulama oluşturun.
2. **Redirect URI** alanına `http://localhost:8080/callback` yazın.
3. Terminalden giriş yapın:

```bash
intra auth login
```

İstendiğinde Client UID ve Client Secret bilgilerini girin (yerelde `0600` izniyle kaydedilir). Tarayıcıda açılan sayfadan `public`, `projects` ve `profile` izinlerini onaylayın.

> **İpucu:** 42 Intra, güvenlik nedeniyle uygulamanızın **Client Secret** bilgisini her ay otomatik olarak yeniler. Aylık yenileme sonrasında giriş veya token yenileme hatası alırsanız [42 Intra OAuth Applications](https://profile.intra.42.fr/oauth/applications) sayfasından yeni Client Secret'ı alıp `intra auth login` komutunu tekrar çalıştırın.

Diğer oturum komutları:

```bash
intra auth status --verify   # Kayıtlı ayarları ve aktif token'ı doğrula
intra auth logout            # Kayıtlı token'ları sil (--all uygulama ayarını da siler)
```

## Komut Referansı

### TUI Dashboard

```bash
intra                        # Tam ekran TUI dashboard'u başlat (etkileşimli terminalde)
intra dashboard              # Doğrudan alt komut (kısayollar: ui, tui)
```

### Profil & Öğrenci Arama

```bash
intra me                     # Profilini, logtime, level çubuğunu, eval ve yeteneklerini göster
intra user <login>           # Başka bir 42 öğrencisinin profilini görüntüle
intra search <sorgu>         # Login ön ekine göre öğrenci ara (-c kampüs, -l statik liste)
intra peers [proje]          # Kampüsünde grup projesi takım arkadaşı bul (--online, --solo-only, --plain)
```

### Projeler & 42 Norm

```bash
intra project list           # Kayıtlı projelerini listele (--status active|finished, --all)
intra project next           # Kampüsünde ve Holy Graph halkanda açık projeleri göster
intra project info [slug]    # Proje açıklaması, XP ve Vogsphere repo bilgilerini göster
intra project clone [slug]   # Vogsphere reponu klonla (-p yalnızca URL yazdırır)
intra project register [slug]   # Halkandaki projeye kayıt ol (--open tarayıcı yedeği)
intra project unregister [slug] # Aktif projeden kaydı sil (-y onay sormaz)
intra project retry [slug]   # Biten bir projeyi yeniden dene (retry)
intra project subject [slug] # Proje subject PDF'ini aç veya indir
intra project open [slug]    # Projeyi tarayıcıda 42 Intra üzerinde aç
intra norm                   # Resmi 42 Norm PDF'ini indir ve aç (--lang fr)
```

### Değerlendirmeler

```bash
intra eval list              # Yaklaşan akran değerlendirmelerini listele
intra eval list --history    # Geçmiş değerlendirmeleri puan, flag ve yorumlarla göster
intra eval clone [id|isim]   # Yaklaşan değerlendirmenin Vogsphere reposunu klonla
```

### Değerlendirme Slotları

```bash
intra slot                   # 7 günlük etkileşimli Görsel Slot Takvimini aç
intra slot list              # Slotları bloklar halinde listele (15 dk ID'ler için --raw)
intra slot available [proje] # Aktif projen için açık değerlendirme slotlarını gör
intra slot open 14:00-16:00  # Zaman aralığı aç (saat geçtiyse otomatik ertesi güne geçer)
intra slot open +1h 2h       # 1 saat sonrasından başlayarak 2 saatlik slot aç
intra slot open tom 15:00-17:00 # Yarın için slot aç
intra slot close             # Mevcut açık slotlara odaklı Görsel Slot Takvimini aç
intra slot close 14:00-16:00 # Belirtilen aralıktaki boş slotları kapat
intra slot close --all -y    # Rezerve edilmemiş tüm gelecek slotları kapat
```

### Kampüs Etkinlikleri

```bash
intra event list             # Kampüs & cursus etkinliklerini listele (--mine, --all)
intra event info [etkinlik]  # Etkinlik saati, kontenjanı, konumu ve açıklamasını gör
intra event register [etkinlik]   # Yaklaşan bir etkinliğe kayıt ol
intra event unregister [etkinlik] # Etkinlik kaydını iptal et (-y onay sormaz)
```

### Kampüs Cluster Haritası

```bash
intra cluster                # Etkileşimli cluster haritasını aç (takma adlar: clusters, cl, map)
intra cluster <login>        # Aktif bir öğrenciyi vurgula ve masasına zıpla (--find)
intra cluster -c k1          # Belirli bir cluster'a odaklan veya filtrele (ör. k1, c2)
intra cluster --plain        # Terminale uyumlu statik kutu çıktısı yazdır (--no-tui)
```

### Önbellek & Genel Bayraklar

```bash
intra cache clear            # Yerelde önbelleğe alınmış API yanıtlarını temizle (~/.cache/42-cli)
```

Tüm komutlarda kullanılabilen genel bayraklar:
- `--no-cache` — Yerel önbelleği atla
- `--json` — Desteklenen komutlarda ham JSON çıktısı ver
- `--debug` — Hatalarda teknik detayları da göster

## TUI Klavye Kısayolları

| Tuş | İşlem |
| --- | --- |
| `1`–`4` / `Tab` / `←` `→` | Profil, Projeler, Eval & Slotlar, Etkinlikler sekmeleri arası geçiş |
| `↑` `↓` / `j` `k` | Seçimi hareket ettir veya kaydır |
| `/` | Canlı arama (Projeler ve Etkinlikler sekmelerinde) |
| `f` | Proje filtresini değiştir (`All` / `Active` / `Finished`) |
| `h` | Yaklaşan / geçmiş değerlendirmeler arasında geçiş yap |
| `Enter` / `Space` | Seçili etkinliğe kayıt ol veya kaydı iptal et |
| `o` | Seçili profil, proje veya etkinliği tarayıcıda aç |
| `r` | Aktif sekmeyi yenile |
| `?` | Kısayol yardım penceresini aç/kapat |
| `q` / `Ctrl+C` | Çıkış |

`intra slot` görsel takvimi içinde: `Space` 15 dk, `1` 1 saat, `2` 2 saat aç/kapa yapar; `←`/`→` gün değiştirir; `Enter`/`s` değişiklikleri uygular; `Esc`/`q` iptal eder.

## İlgili Projeler

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — 42 sınavlarına daha iyi hazırlanabilmeniz için tasarlanmış pratik shell aracı.

## Katkıda Bulunma

Katkılar, hata bildirimleri ve çeviriler her zaman memnuniyetle karşılanır. Bir issue açabilir veya pull request gönderebilirsiniz.

## Geliştirici

**[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`) tarafından geliştirilmektedir.

## Lisans

Copyright (c) 2026 Emre Akdik — Tüm hakları saklıdır. Kişisel, ticari olmayan kullanım ve bu repoya Pull Request ile katkı sağlamak serbesttir; yazılı izin olmadan yeniden dağıtım, başka adla yayınlama ve ticari kullanım yasaktır. Detaylar için [LICENSE](../../LICENSE) dosyasına bakın.
