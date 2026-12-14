[English](../../README.md) | [Türkçe](./README.tr.md) | [Français](./README.fr.md) | **Español** | [Português](./README.pt.md)

# 42-cli

`42-cli` lleva la **Intra de 42** a tu terminal mediante el comando `intra`. Inspirado en `gh`, combina comandos CLI rápidos con un panel interactivo ASCII/TUI para gestionar tus proyectos, repositorios, evaluaciones y perfil sin esperar al navegador.

> **Estado:** En desarrollo — etapa inicial.

## Funcionalidades previstas

- **Panel interactivo ASCII/TUI:** Consulta tu perfil de Intra, nivel, habilidades, wallet, puntos de evaluación, ubicación en el campus y estadísticas de logtime en una sola vista.
- **Gestión de proyectos:** Lista tus proyectos, consulta las inscripciones disponibles, regístrate, cancela tu registro, reintenta proyectos (retry) y clona repositorios de Vogsphere.
- **Acceso a documentación:** Descarga o abre los PDFs de los subjects de proyectos y el PDF de la Norme 42 directamente desde la CLI.
- **Evaluaciones y slots:** Revisa tus próximas evaluaciones, clona los repositorios a evaluar y lista, crea o elimina slots de evaluación.
- **Eventos del campus:** Explora los próximos eventos del campus e inscríbete o cancela tu inscripción desde la terminal.

## Uso previsto

```bash
intra                         # Iniciar el panel TUI interactivo
intra auth login              # Autenticarse con 42 Intra (OAuth2)
intra me                      # Ver el resumen de tu perfil
intra project list            # Listar tus proyectos y estados
intra project register libft  # Registrarse en un proyecto
intra project clone libft     # Clonar tu repositorio de Vogsphere
intra project subject libft   # Obtener el PDF del subject del proyecto
intra norm                    # Abrir el PDF de la Norme 42
intra eval list               # Mostrar las próximas evaluaciones
intra slot list               # Gestionar slots de evaluación
```

## Proyectos relacionados

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Una shell de práctica diseñada para prepararte mejor para los exámenes de 42.

## Contribuir

Las contribuciones, reportes de errores y traducciones son bienvenidos. No dudes en abrir un issue o enviar una pull request.

## Autor

Creado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licencia

Copyright (c) 2026 Emre Akdik — Todos los derechos reservados. Se permite el uso personal no comercial y el envío de Pull Requests a este repositorio; se prohíbe la redistribución, republicación bajo otro nombre y el uso comercial sin permiso por escrito. Consulta [LICENSE](../../LICENSE) para más detalles.
