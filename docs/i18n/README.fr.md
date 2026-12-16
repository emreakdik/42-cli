[English](../../README.md) | [Türkçe](./README.tr.md) | **Français** | [Español](./README.es.md) | [Português](./README.pt.md)

# 42-cli

`42-cli` apporte l'**Intra de l'école 42** dans votre terminal via la commande `intra`. Inspiré de `gh`, il combine des commandes CLI rapides et un tableau de bord ASCII/TUI plein écran pour consulter votre profil, parcourir les projets de votre campus, gérer vos créneaux d'évaluation, cloner vos dépôts Vogsphere et rejoindre des événements sans attendre le navigateur.

## Fonctionnalités

- **Tableau de bord TUI plein écran (`intra` / `intra dashboard`) :** Interface à 4 onglets compatible avec les terminaux transparents (`AdaptiveColor`), bannière ASCII `42`, **carte thermique ASCII du logtime**, explorateur de projets, vue évaluations & créneaux et inscription aux événements du campus.
- **Prise en charge des campus mondiaux et des anneaux Holy Graph (`intra project`) :** Distingue les parcours `42next` et `42cursus` classique pour n'importe quel campus 42, filtre les inscriptions disponibles selon votre anneau Holy Graph actuel, ouvre un sélecteur interactif au clavier si aucun argument n'est fourni, clone les dépôts Vogsphere en toute sécurité et explique clairement les blocages d'inscription.
- **Planificateur visuel de créneaux & raccourcis rapides (`intra slot`) :** Grille interactive sur 7 jours par tranches de 15 minutes (`1` pour 1h, `2` pour 2h, `Space` pour 15 min) et commandes courtes comme `intra slot open 14:00-16:00`, `intra slot open +1h 2h` ou `intra slot close --all`.
- **Évaluations par les pairs (`intra eval`) :** Affiche les évaluations à venir ou passées avec notes, flags et commentaires, et clone les dépôts Vogsphere à évaluer.
- **Événements du campus (`intra event`) :** Parcourt les événements filtrés par cursus, vérifie les places disponibles et gère votre inscription depuis le terminal.
- **Recherche d'étudiants & Norme 42 (`intra search`, `intra user`, `intra norm`) :** Recherche des étudiants par préfixe de login (globalement ou sur votre campus) et télécharge/met en cache le PDF officiel de la Norme 42 ainsi que les sujets de projets.
- **Adapté aux postes des clusters 42 (sans `sudo`) :** Compile un binaire statique `CGO_ENABLED=0` installé dans `~/.local/bin/intra`, respecte une limite de `1.5 req/s` sous le plafond de l'Intra (`2 req/s`), met les réponses en cache dans `~/.cache/42-cli/` et stocke les jetons OAuth2 dans `~/.config/42-cli/` avec les permissions `0600`.

## Installation (sans `sudo`)

### Installateur de binaire précompilé (Recommandé pour les clusters 42)

Aucun outil Go ni `sudo` requis — télécharge un petit binaire statique (~10 Mo) pour Linux/macOS (`amd64`/`arm64`) avec vérification SHA256 et l'installe dans `~/.local/bin/intra` :

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Assurez-vous que `~/.local/bin` figure dans votre `PATH` (`~/.zshrc` ou `~/.bashrc`) :

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### Depuis les sources

```bash
git clone https://github.com/emreakdik/42-cli.git
cd 42-cli
make install
```

Cette commande compile un binaire statique et l'installe dans `~/.local/bin/intra` (modifiable avec `INSTALL_DIR=/autre/chemin make install`). Si Go n'est pas installé sur la machine, `make install` télécharge automatiquement le binaire précompilé.

### Avec Go

```bash
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

Assurez-vous que `$(go env GOPATH)/bin` figure dans votre `PATH`.

## Démarrage rapide (Configuration OAuth2 Intra 42)

1. Ouvrez [Applications OAuth Intra 42](https://profile.intra.42.fr/oauth/applications) et créez une application.
2. Définissez la **Redirect URI** sur `http://localhost:8080/callback`.
3. Connectez-vous depuis votre terminal :

```bash
intra auth login
```

Saisissez votre Client UID et votre Client Secret lorsqu'ils sont demandés (enregistrés localement en `0600`). Votre navigateur s'ouvrira pour autoriser les scopes `public`, `projects` et `profile`.

Autres commandes d'authentification :

```bash
intra auth status --verify   # Vérifier la configuration et le jeton actif
intra auth logout            # Supprimer les jetons (--all supprime aussi la config client)
```

## Référence des commandes

### Tableau de bord TUI

```bash
intra                        # Lancer le tableau de bord TUI plein écran (terminal interactif)
intra dashboard              # Sous-commande explicite (alias : ui, tui)
```

### Profil & Recherche d'étudiants

```bash
intra me                     # Afficher votre profil, logtime, barre de niveau, evals et skills
intra user <login>           # Consulter le profil d'un autre étudiant 42
intra search <requête>       # Rechercher par préfixe de login (-c campus, -l liste statique)
```

### Projets & Norme 42

```bash
intra project list           # Lister vos projets (--status active|finished, --all)
intra project next           # Lister les projets accessibles sur votre campus et anneau Holy Graph
intra project info [slug]    # Afficher description, XP et dépôt Vogsphere
intra project clone [slug]   # Cloner votre dépôt Vogsphere (-p affiche uniquement l'URL)
intra project register [slug]   # S'inscrire à un projet de votre anneau (--open en secours)
intra project unregister [slug] # Se désinscrire d'un projet actif (-y sans confirmation)
intra project retry [slug]   # Relancer un projet terminé (retry)
intra project subject [slug] # Ouvrir ou télécharger le PDF du sujet
intra project open [slug]    # Ouvrir la page du projet sur l'Intra 42
intra norm                   # Télécharger et ouvrir le PDF officiel de la Norme 42 (--lang fr)
```

### Évaluations

```bash
intra eval list              # Lister les prochaines évaluations
intra eval list --history    # Lister les évaluations passées avec notes, flags et commentaires
intra eval clone [id|nom]    # Cloner le dépôt Vogsphere d'une évaluation à venir
```

### Créneaux d'évaluation

```bash
intra slot                   # Ouvrir le planificateur visuel de créneaux sur 7 jours
intra slot list              # Lister vos créneaux groupés par blocs (--raw pour les IDs 15 min)
intra slot available [proj]  # Voir les créneaux ouverts pour un projet actif
intra slot open 14:00-16:00  # Ouvrir une plage horaire (passe à demain si l'heure est passée)
intra slot open +1h 2h       # Ouvrir 2h à partir de maintenant +1h (aligné sur 15 min)
intra slot open tom 15:00-17:00 # Ouvrir des créneaux demain
intra slot close             # Ouvrir le planificateur ciblé sur vos créneaux ouverts
intra slot close 14:00-16:00 # Fermer les créneaux libres dans une plage horaire
intra slot close --all -y    # Fermer tous les créneaux libres à venir
```

### Événements du campus

```bash
intra event list             # Lister les événements du campus & cursus (--mine, --all)
intra event info [événement] # Voir date, places, lieu et description d'un événement
intra event register [événement]   # S'inscrire à un événement à venir
intra event unregister [événement] # Annuler son inscription (-y sans confirmation)
```

### Carte des Clusters

```bash
intra cluster                # Ouvrir la carte interactive des clusters (alias : clusters, cl, map)
intra cluster <login>        # Mettre en évidence et trouver un étudiant actif (--find)
intra cluster -c k1          # Cibler ou filtrer un cluster précis (ex. k1, c2)
intra cluster --plain        # Afficher la grille statique dans le terminal (--no-tui)
```

### Cache & Options globales

```bash
intra cache clear            # Vider le cache local des réponses (~/.cache/42-cli)
```

Options globales disponibles sur chaque commande :
- `--no-cache` — Ignorer le cache local
- `--json` — Afficher la sortie JSON brute lorsque disponible
- `--debug` — Afficher les détails techniques en cas d'erreur

## Raccourcis clavier TUI

| Touche | Action |
| --- | --- |
| `1`–`4` / `Tab` / `←` `→` | Changer d'onglet (Profil, Projets, Evals & Créneaux, Événements) |
| `↑` `↓` / `j` `k` | Déplacer la sélection ou faire défiler |
| `/` | Recherche en direct (onglets Projets et Événements) |
| `f` | Changer le filtre de projets (`All` / `Active` / `Finished`) |
| `h` | Basculer entre évaluations à venir et historique |
| `Enter` / `Space` | S'inscrire ou se désinscrire de l'événement sélectionné |
| `o` | Ouvrir le profil, projet ou événement actif dans le navigateur |
| `r` | Actualiser l'onglet actif |
| `?` | Afficher / masquer l'aide clavier |
| `q` / `Ctrl+C` | Quitter |

Dans le planificateur `intra slot` : `Space` bascule 15 min, `1` bascule 1h, `2` bascule 2h, `←`/`→` change de jour, `Enter`/`s` applique, `Esc`/`q` annule.

## Projets associés

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Un shell d'entraînement conçu pour mieux vous préparer aux examens de 42.

## Contribuer

Les contributions, signalements de bugs et traductions sont les bienvenus. N'hésitez pas à ouvrir une issue ou soumettre une pull request.

## Auteur

Créé par **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licence

Copyright (c) 2026 Emre Akdik — Tous droits réservés. L'utilisation personnelle, non commerciale et les Pull Requests vers ce dépôt sont autorisées ; la redistribution, le changement de marque et l'utilisation commerciale sont interdits sans autorisation écrite. Consultez [LICENSE](../../LICENSE) pour plus de détails.
