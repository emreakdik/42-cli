[English](../../README.md) | **Türkçe** | [Français](./README.fr.md) | [Español](./README.es.md) | [Português](./README.pt.md)

# 42-cli

`42-cli`, **42 Okulu Intra** deneyimini `intra` komutuyla terminalinize taşır. `gh` aracından ilham alarak hızlı CLI komutlarını etkileşimli bir ASCII/TUI arayüzüyle birleştirir; böylece tarayıcıda vakit kaybetmeden projelerinizi, repolarınızı, değerlendirmelerinizi ve profil bilgilerinizi yönetebilirsiniz.

> **Durum:** Geliştirme aşamasında — erken sürüm.

## Planlanan Özellikler

- **Etkileşimli ASCII/TUI Arayüzü:** Intra profilinizi, seviyenizi, yeteneklerinizi (skills), cüzdanınızı (wallet), değerlendirme puanlarınızı, kampüs konumunuzu ve logtime istatistiklerinizi tek bir terminal ekranında görüntüleyin.
- **Proje Yönetimi:** Projelerinizi listeleyin, kayıt olabileceğiniz projeleri görün, projelere kayıt olun, kayıttan çıkın, projeleri yeniden deneyin (retry) ve Vogsphere repolarınızı klonlayın.
- **Dokümantasyon Erişimi:** Proje subject PDF'lerini ve 42 Norm PDF'ini doğrudan terminalden indirin veya açın.
- **Değerlendirmeler ve Slotlar:** Yaklaşan değerlendirmeleri görüntüleyin, değerlendireceğiniz repoları klonlayın ve değerlendirme slotlarınızı listeleyin, açın veya silin.
- **Kampüs Etkinlikleri:** Yaklaşan kampüs etkinliklerini inceleyin ve terminal üzerinden kayıt olun veya kaydınızı iptal edin.

## Planlanan Kullanım

```bash
intra                         # Etkileşimli TUI arayüzünü başlat
intra auth login              # 42 Intra ile giriş yap (OAuth2)
intra me                      # Profil özetini görüntüle
intra project list            # Projelerini ve durumlarını listele
intra project register libft  # Bir projeye kayıt ol
intra project clone libft     # Vogsphere reponu klonla
intra project subject libft   # Proje subject PDF'ini getir
intra norm                    # 42 Norm PDF'ini aç
intra eval list               # Yaklaşan değerlendirmeleri göster
intra slot list               # Değerlendirme slotlarını yönet
```

## İlgili Projeler

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — 42 sınavlarına daha iyi hazırlanabilmeniz için tasarlanmış pratik shell aracı.

## Katkıda Bulunma

Katkılar, hata bildirimleri ve çeviriler her zaman memnuniyetle karşılanır. Bir issue açabilir veya pull request gönderebilirsiniz.

## Geliştirici

**[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`) tarafından geliştirilmektedir.

## Lisans

Copyright (c) 2026 Emre Akdik — Tüm hakları saklıdır. Kişisel, ticari olmayan kullanım ve bu repoya Pull Request ile katkı sağlamak serbesttir; yazılı izin olmadan yeniden dağıtım, başka adla yayınlama ve ticari kullanım yasaktır. Detaylar için [LICENSE](../../LICENSE) dosyasına bakın.
