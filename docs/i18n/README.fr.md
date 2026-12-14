[English](../../README.md) | [Türkçe](./README.tr.md) | **Français** | [Español](./README.es.md) | [Português](./README.pt.md)

# 42-cli

`42-cli` apporte l'**Intra de l'école 42** dans votre terminal via la commande `intra`. Inspiré de `gh`, il combine des commandes CLI rapides avec une interface ASCII/TUI interactive afin de gérer vos projets, dépôts, évaluations et informations de profil sans attendre le chargement du navigateur.

> **Statut :** En cours de développement — version préliminaire.

## Fonctionnalités prévues

- **Tableau de bord ASCII/TUI interactif :** Consultez votre profil Intra, niveau, compétences, wallet, points d'évaluation, emplacement sur le campus et statistiques de logtime dans une vue unique.
- **Gestion des projets :** Listez vos projets, vérifiez les inscriptions disponibles, inscrivez-vous, désinscrivez-vous, relancez un projet (retry) et clonez vos dépôts Vogsphere.
- **Accès à la documentation :** Téléchargez ou ouvrez les PDF des sujets de projets et le PDF de la Norme 42 directement depuis le terminal.
- **Évaluations et créneaux (slots) :** Consultez les évaluations à venir, clonez les dépôts à évaluer et listez, créez ou supprimez vos créneaux d'évaluation.
- **Événements du campus :** Parcourez les événements à venir et inscrivez-vous ou désinscrivez-vous depuis le terminal.

## Utilisation prévue

```bash
intra                         # Lancer le tableau de bord TUI interactif
intra auth login              # S'authentifier avec l'Intra 42 (OAuth2)
intra me                      # Afficher le résumé du profil
intra project list            # Lister vos projets et leurs statuts
intra project register libft  # S'inscrire à un projet
intra project clone libft     # Cloner votre dépôt Vogsphere
intra project subject libft   # Récupérer le PDF du sujet du projet
intra norm                    # Ouvrir le PDF de la Norme 42
intra eval list               # Afficher les évaluations à venir
intra slot list               # Gérer les créneaux d'évaluation
```

## Projets associés

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Un shell d'entraînement conçu pour mieux préparer les examens de 42.

## Contribution

Les contributions, signalements de bugs et traductions sont les bienvenus. N'hésitez pas à ouvrir une issue ou à soumettre une pull request.

## Auteur

Créé par **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licence

Copyright (c) 2026 Emre Akdik — Tous droits réservés. L'utilisation personnelle non commerciale et les Pull Requests vers ce dépôt sont autorisées ; la redistribution, la republication sous un autre nom et l'utilisation commerciale sont interdites sans autorisation écrite. Voir [LICENSE](../../LICENSE) pour plus de détails.
