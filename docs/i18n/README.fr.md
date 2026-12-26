[English](../../README.md) | [Türkçe](README.tr.md) | **Français** | [Español](README.es.md) | [Português](README.pt.md)

# 42-cli

`42-cli` apporte **l'Intra de l'école 42** directement dans votre terminal avec la commande `intra`. Consulter la carte des clusters, trouver des coéquipiers pour votre prochain projet de groupe, ouvrir des créneaux d'évaluation ou cloner un dépôt Vogsphere devient simple et rapide — sans jongler entre les onglets du navigateur.

> *`42-cli` est un projet communautaire non officiel créé par des étudiants et n'est ni affilié à, ni maintenu par l'école 42.*

---

## Démarrage rapide

### 1. Installer (Sans `sudo`)

Fonctionne directement sur les postes de cluster 42 (Linux & macOS, `amd64`/`arm64`) :

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Assurez-vous que `~/.local/bin` est dans votre `PATH` (`~/.zshrc` ou `~/.bashrc`) :

```bash
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Autres options d'installation (depuis les sources ou avec Go)</summary>

```bash
# Depuis les sources
git clone https://github.com/emreakdik/42-cli.git && cd 42-cli && make install

# Ou avec Go
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

</details>

### 2. Se connecter (En un clic)

```bash
intra auth login
```

Votre navigateur ouvre l'Intra 42 pour autoriser l'accès — aucune création manuelle d'application OAuth n'est nécessaire. Vos jetons restent stockés localement (`0600`).

> Vous préférez utiliser votre propre application OAuth 42 ? Exécutez `intra auth login --custom` à tout moment.

---

## Fonctionnalités principales

- **Tableau de bord TUI plein écran (`intra`) :** Une interface claire à 6 onglets réunissant votre profil et heatmap de logtime ASCII, vos projets, évaluations & créneaux, événements du campus, la carte des clusters en direct et le chat du campus.
- **Carte des clusters en direct (`intra cluster`) :** Voyez qui est installé sur quel poste de votre campus. S'adapte automatiquement à la taille du terminal, met en évidence votre poste et vos amis, affiche une fiche détaillée avec `Enter` et ouvre le profil Intra avec `o`.
- **Chat du campus & messages privés (`intra chat`) :** Un salon facultatif par campus des messages en tête-à-tête et des salons pour les projets auxquels vous êtes inscrit, avec blocage et signalement intégrés. Appuyez sur `c` sur un étudiant dans la carte des clusters ou la recherche de coéquipiers pour lui écrire ; il reçoit le message s'il a lui aussi rejoint le chat. Appuyez sur `c` sur un projet (ou `p` dans la recherche de coéquipiers) pour ouvrir son salon. Les messages du salon du campus sont supprimés après 24 heures, ceux des salons de projet et les privés après 7 jours. Rien n'est chiffré de bout en bout. Nécessite la connexion en un clic.
- **Recherche de coéquipiers (`intra peers`) :** Besoin d'un partenaire pour un projet de groupe ? Affiche les étudiants de votre campus inscrits au même projet qui cherchent encore une équipe ou ont une équipe ouverte — les étudiants présents en cluster apparaissent en premier. Appuyez sur `Enter` pour voir le profil ou `o` pour l'ouvrir dans l'Intra.
- **Projets, Holy Graph & Norme 42 (`intra project`, `intra norm`) :** Parcourez vos projets actifs, découvrez les prochains projets de votre anneau Holy Graph (`42next` & `42cursus`), clonez vos dépôts Vogsphere, lisez les sujets et ouvrez le PDF officiel de la Norme 42.
- **Planificateur de créneaux & Évaluations (`intra slot`, `intra eval`) :** Ouvrez ou fermez vos créneaux dans une grille interactive sur 7 jours — ou via des raccourcis comme `intra slot open +1h 2h` — et clonez les dépôts d'évaluation en une commande.
- **Événements du campus & Recherche (`intra event`, `intra search`, `intra me`) :** Inscrivez-vous aux événements, consultez votre profil ou recherchez des pairs par préfixe de login.
- **Pensé pour les clusters & Mise à jour intégrée (`intra update`, `intra lang`) :** Binaire statique unique, nouvelles tentatives automatiques avec indicateur de chargement discret, mise à jour vérifiée par SHA256 et 5 langues (`en`, `tr`, `fr`, `es`, `pt`).

---

## Référence des commandes

### Tableau de bord
```bash
intra                           # Lancer le tableau de bord TUI à 6 onglets
intra dashboard                 # Commande explicite (alias : ui, tui)
intra chat                      # Ouvrir le salon de discussion du campus
intra chat <login>              # Écrire à un étudiant de votre campus
intra chat -p minishell         # Ouvrir le salon d'un projet auquel vous êtes inscrit
```

### Carte des clusters
```bash
intra cluster                   # Ouvrir la carte interactive des clusters (alias : cl, map)
intra cluster <login>           # Surligner et sauter vers un étudiant connecté
intra cluster -c k1             # Cibler ou filtrer un cluster précis
intra cluster --plain           # Afficher une carte statique sans TUI
```

### Peer Finder (Projets de groupe)
```bash
intra peers                     # Détecter votre projet de groupe actif et trouver des coéquipiers
intra peers minishell           # Trouver des coéquipiers pour un projet précis
intra peers minishell --online  # Uniquement les candidats connectés en cluster
intra peers --solo-only         # Uniquement les étudiants sans équipe
intra peers --plain             # Afficher une liste statique sans vue interactive
```
*(Également disponible via `intra project peers [projet]` ou `intra pf [projet]`.)*

### Projets & Norme 42
```bash
intra project list              # Lister vos projets actifs et terminés
intra project next              # Voir les projets disponibles dans votre Holy Graph
intra project info [slug]       # Voir XP, description, objectifs et dépôt
intra project clone [slug]      # Cloner votre dépôt Vogsphere (-p affiche l'URL)
intra project register [slug]   # S'inscrire à un projet (ou unregister / retry)
intra project subject [slug]    # Télécharger et ouvrir le sujet PDF
intra norm                      # Télécharger et ouvrir le PDF de la Norme 42 (--lang fr)
```

### Créneaux & Évaluations
```bash
intra slot                      # Ouvrir le planificateur visuel sur 7 jours
intra slot open +1h 2h          # Ouvrir 2h de créneaux à partir de dans 1h
intra slot open 14:00-16:00     # Ouvrir une plage horaire
intra slot close --all -y       # Fermer tous les créneaux libres à venir
intra eval list                 # Lister les évaluations à venir (--history pour l'historique)
intra eval clone [id|nom]       # Cloner le dépôt d'une évaluation à venir
```

### Événements du campus
```bash
intra event list                # Lister les événements à venir (--mine, --all)
intra event register [événement]   # S'inscrire à un événement
intra event unregister [événement] # Annuler son inscription (-y sans confirmation)
```

### Profil & Recherche
```bash
intra me                        # Voir votre profil, logtime, niveau, évals et compétences
intra user <login>              # Consulter le profil d'un autre étudiant
intra search <requête>          # Chercher des étudiants par préfixe (-c campus)
```

### Paramètres, Mises à jour & Options globales
```bash
intra update                    # Vérifier et installer la dernière version (--check, -y)
intra lang                      # Choisir la langue d'affichage (en, tr, fr, es, pt)
intra auth status --verify      # Vérifier l'état de la session
intra auth logout               # Se déconnecter (--all supprime aussi la config)
intra cache clear               # Vider le cache API local (~/.cache/42-cli)
```

Options globales disponibles sur chaque commande : `--no-cache` · `--json` · `--debug`

---

## Raccourcis clavier TUI

| Touche | Action |
| :--- | :--- |
| `Tab` / `1`–`6` | Changer entre Profil, Projets, Évals & Slots, Événements, Clusters, Chat |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | Naviguer dans les listes, défiler ou parcourir la grille de cluster |
| `PgUp` / `PgDn` / `[` `]` | Changer de sous-cluster dans l'onglet Clusters |
| `z` / `+` `-` | Changer la densité d'affichage (`auto`, `normal`, `compact`, `mini`, `micro`) |
| `m` / `Home` | Aller directement à votre poste dans l'onglet Clusters |
| `/` · `f` · `h` | Chercher (Projets/Événements) · Filtrer les projets · Historique des évals |
| `Enter` | Voir la fiche profil (Clusters/Peers) ou s'inscrire/se désinscrire |
| `c` | Écrire à l'étudiant sélectionné (Clusters/Peers) ou ouvrir le salon du projet sélectionné (Projets) |
| `Esc` | Chat : liste des chats. Tapez pour trouver une personne ou un projet ; débloquer et quitter sont ici aussi |
| `↑` → `Enter` | Chat : choisir un message, puis écrire à son auteur, bloquer, signaler ou supprimer le vôtre. Écrivez `@login` pour mentionner quelqu'un |
| `o` | Ouvrir le profil, projet, événement ou étudiant dans le navigateur |
| `r` | Actualiser la vue active |
| `?` · `q` | Aide · Quitter |

---

## Contribuer

Retours, rapports de bugs, idées et traductions sont toujours les bienvenus — n'hésitez pas à ouvrir une issue ou une pull request.

## Auteur

Créé par **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licence

Copyright (c) 2026 Emre Akdik — Tous droits réservés. L'usage personnel non commercial et les Pull Requests vers ce dépôt sont autorisés ; la redistribution, le changement de marque et l'usage commercial sont interdits sans autorisation écrite. Voir [LICENSE](../../LICENSE).
