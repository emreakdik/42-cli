[English](../../README.md) | **Türkçe** | [Français](README.fr.md) | [Español](README.es.md) | [Português](README.pt.md)

# 42-cli

`42-cli`, **42 Okulu Intra** deneyimini `intra` komutuyla doğrudan terminaline getirir. Kampüs cluster'larına göz atmak, grup projen için takım arkadaşı bulmak, değerlendirme slotu açmak ya da Vogsphere reponu klonlamak için tarayıcı sekmeleri arasında dolaşmana gerek kalmaz — her şey kısa bir komutla elinin altında.

> *`42-cli`, öğrenciler tarafından geliştirilen resmi olmayan bir topluluk projesidir; 42 School ile resmi bir bağı yoktur.*

---

## Hızlı Başlangıç

### 1. Kurulum (`sudo` gerektirmez)

42 okul bilgisayarlarında doğrudan çalışır (Linux & macOS, `amd64`/`arm64`):

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

`~/.local/bin` dizininin `PATH` içinde olduğundan emin ol (`~/.zshrc` veya `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Diğer kurulum seçenekleri (kaynaktan veya Go ile)</summary>

```bash
# Kaynaktan derleyerek
git clone https://github.com/emreakdik/42-cli.git && cd 42-cli && make install

# Veya Go ile
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

</details>

### 2. Giriş Yap (Tek Tıkla)

```bash
intra auth login
```

Tarayıcıda 42 Intra onay sayfası açılır — elle OAuth uygulaması oluşturmana gerek kalmaz. Oturum bilgilerin yalnızca kendi bilgisayarında (`0600` izniyle) güvenle saklanır.

> Kendi 42 OAuth uygulamanı kullanmak istersen istediğin zaman `intra auth login --custom` çalıştırabilirsin.

---

## Öne Çıkanlar

- **Tam Ekran TUI Dashboard (`intra`):** Profilin & ASCII logtime ısı haritan, projelerin, değerlendirme & slotların, kampüs etkinlikleri ve canlı cluster haritasını tek ekranda toplayan 5 sekmeli sade arayüz.
- **Canlı Kampüs Cluster Haritası (`intra cluster`):** Kampüsünde kimin hangi masada oturduğunu gör. Terminal boyutuna otomatik uyum sağlar, kendi masanı ve aradığın arkadaşlarını vurgular; `Enter` ile profil kartını, `o` ile Intra sayfasını açar.
- **Kampüs Sohbeti & Özel Mesaj (`intra chat`):** Her kampüse, isteyenin katıldığı tek ortak oda, birebir mesajlaşma ve kayıtlı olduğun projelerin odaları; engelleme ve bildirme hazır. `intra cluster` veya `intra peers` ekranında birinin üstündeyken `c` ile yaz; o da sohbete katıldıysa mesajını alır. Takım arkadaşı bulucuda `p` proje odasını açar. Kampüs odası mesajları 24 saat, proje odası ve özel mesajlar 7 gün sonra silinir. Hiçbiri uçtan uca şifreli değildir. Tek tıkla giriş gerektirir. Kendi 42 uygulamanı kullanıyorsan `intra auth login --one-click` ile geçebilirsin.
- **Grup Projesi Takım Arkadaşı Bulucu (`intra peers`):** Takım arkadaşı mı arıyorsun? Kampüsünde aynı grup projesine kayıtlı olup henüz takım kurmamış veya açık takımı olan öğrencileri listeler — şu an cluster'da oturanlar en üstte görünür. `Enter` ile profilini incele, `o` ile Intra'da aç.
- **Projeler, Holy Graph & 42 Norm (`intra project`, `intra norm`):** Aktif projelerini gör, Holy Graph halkanda açabileceğin sıradaki projeleri (`42next` & `42cursus`) listele, Vogsphere repolarını klonla, subject ve resmi 42 Norm PDF'lerini aç.
- **Görsel Slot Takvimi & Değerlendirmeler (`intra slot`, `intra eval`):** 7 günlük interaktif takvimle veya `intra slot open +1h 2h` gibi pratik kısayollarla slot aç/kapat; değerlendireceğin arkadaşının reposunu tek komutla klonla.
- **Kampüs Etkinlikleri & Öğrenci Arama (`intra event`, `intra search`, `intra me`):** Etkinliklere terminalden kayıt ol, profil özetini gör veya login ön ekine göre öğrenci ara.
- **42 Bilgisayarlarına Uygun & Otomatik Güncelleme (`intra update`, `intra lang`):** Tek statik binary, Intra yavaşladığında akıllı yeniden deneme + yükleme göstergesi, SHA256 doğrulamalı yerinde güncelleme ve 5 dil desteği (`en`, `tr`, `fr`, `es`, `pt`).

---

## Komut Rehberi

### Dashboard
```bash
intra                           # 5 sekmeli etkileşimli TUI dashboard'u aç
intra dashboard                 # Açık alt komut (kısayollar: ui, tui)
intra chat                      # Sohbetlerini aç
intra chat <login>              # Kampüsündeki birine özel mesaj at
intra chat -p minishell         # Kayıtlı olduğun bir projenin odasını aç
```

### Kampüs Cluster Haritası
```bash
intra cluster                   # Canlı, terminale uyumlu cluster haritasını aç (kısayol: cl, map)
intra cluster <login>           # Oturan bir öğrenciyi vurgula ve masasına zıpla
intra cluster -c k1             # Belirli bir cluster'a odaklan veya filtrele
intra cluster --plain           # TUI açmadan statik kutu görünümü yazdır
```

### Takım Arkadaşı Bulucu (Grup Projeleri)
```bash
intra peers                     # Kayıtlı grup projeni otomatik algıla ve takım arkadaşı bul
intra peers minishell           # Belirli bir grup projesi için kampüsteki adayları gör
intra peers minishell --online  # Sadece şu an cluster'da oturan adayları listele
intra peers --solo-only         # Sadece henüz hiç takım kurmamış öğrencileri göster
intra peers --plain             # Etkileşimli liste yerine statik çıktı yazdır
```
*(Ayrıca `intra project peers [proje]` veya `intra pf [proje]` şeklinde de kullanılabilir.)*

### Projeler & 42 Norm
```bash
intra project list              # Aktif ve biten projelerini listele
intra project next              # Holy Graph halkanda açabileceğin projeleri gör
intra project info [slug]       # XP, açıklama, hedefler ve repo bilgilerini gör
intra project clone [slug]      # Vogsphere reponu klonla (-p sadece URL'yi yazar)
intra project register [slug]   # Projeye kayıt ol (veya unregister / retry)
intra project subject [slug]    # Proje subject PDF'ini indir ve aç
intra norm                      # Resmi 42 Norm PDF'ini indir ve aç (--lang fr)
```

### Değerlendirme Slotları & Değerlendirmeler
```bash
intra slot                      # 7 günlük etkileşimli Görsel Slot Takvimini aç
intra slot open +1h 2h          # 1 saat sonrası için 2 saatlik slot aç
intra slot open 14:00-16:00     # Saat aralığı aç (saat geçtiyse otomatik yarına alır)
intra slot close --all -y       # Rezerve edilmemiş tüm gelecek slotları kapat
intra eval list                 # Yaklaşan değerlendirmeleri listele (--history ile geçmiş)
intra eval clone [id|ad]        # Yaklaşan değerlendirmenin peer reposunu klonla
```

### Kampüs Etkinlikleri
```bash
intra event list                # Yaklaşan kampüs etkinliklerini listele (--mine, --all)
intra event register [etkinlik] # Bir etkinliğe kayıt ol
intra event unregister [etkinlik] # Etkinlik kaydını iptal et (-y onay sormaz)
```

### Profil & Arama
```bash
intra me                        # Profilini, logtime, seviye, eval ve yeteneklerini gör
intra user <login>              # Başka bir öğrencinin profilini incele
intra search <sorgu>            # Login ön ekine göre öğrenci ara (-c kampüs)
```

### Ayarlar, Güncelleme & Genel Bayraklar
```bash
intra update                    # Yeni sürümü kontrol et ve yerinde güncelle (--check, -y)
intra lang                      # Görüntüleme dilini seç (en, tr, fr, es, pt)
intra auth status --verify      # Kayıtlı oturumu kontrol et
intra auth logout               # Çıkış yap (--all kayıtlı ayarları da siler)
intra cache clear               # Yerel API önbelleğini temizle (~/.cache/42-cli)
```

Her komutta kullanılabilen genel bayraklar: `--no-cache` · `--json` · `--debug`

---

## TUI Klavye Kısayolları

| Tuş | İşlem |
| :--- | :--- |
| `Tab` / `1`–`5` | Profil, Projeler, Değ. & Slot, Etkinlikler ve Cluster sekmeleri arası geç |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | Listelerde gez, kaydır veya cluster ızgarasında dolaş |
| `PgUp` / `PgDn` / `[` `]` | Cluster sekmesinde alt cluster'lar arası geç |
| `z` / `+` `-` | Cluster görünüm yoğunluğunu değiştir (`auto`, `normal`, `compact`, `mini`, `micro`) |
| `m` / `Home` | Cluster sekmesinde kendi masana zıpla |
| `/` · `f` · `h` | Ara (Projeler/Etkinlikler) · Proje filtresi · Eval geçmişi |
| `Enter` | Profil kartını aç (Cluster/Peers) veya seçili etkinliğe kayıt/iptal |
| `c` | Seçili öğrenciye mesaj at (`intra cluster`, `intra peers`) |
| `Esc` | Chat: sohbet listesine dön; orada yazarak kişi veya proje bul. Engeli kaldırma ve ayrılma listenin altında |
| `↑` → `Enter` | Chat: mesaj seç; yazarına mesaj at, engelle, bildir veya kendi mesajını sil. Birinden bahsetmek için `@login` yaz |
| `o` | Aktif profil, proje, etkinlik veya öğrenciyi tarayıcıda aç |
| `r` | Aktif görünümü yenile |
| `?` · `q` | Yardım · Çıkış |

---

## Katkıda Bulunma

Geri bildirim, hata bildirimi, yeni fikirler ve çeviriler her zaman memnuniyetle karşılanır — issue açabilir veya pull request gönderebilirsin.

## Geliştirici

**[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`) tarafından geliştirildi.

## Lisans

Copyright (c) 2026 Emre Akdik — Tüm hakları saklıdır. Kişisel, ticari olmayan kullanım ve bu depoya Pull Request gönderimi serbesttir; yazılı izin olmadan yeniden dağıtım, yeniden markalama ve ticari kullanım yasaktır. Detaylar için [LICENSE](../../LICENSE) dosyasına bakın.
