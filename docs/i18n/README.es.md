[English](../../README.md) | [Türkçe](./README.tr.md) | [Français](./README.fr.md) | **Español** | [Português](./README.pt.md)

# 42-cli

`42-cli` lleva la **Intra de 42** a tu terminal mediante el comando `intra`. Inspirado en `gh`, combina flujos rápidos por CLI con un panel interactivo ASCII/TUI a pantalla completa para consultar tu perfil, gestionar proyectos del campus, abrir o cerrar slots de evaluación, clonar repositorios Vogsphere y apuntarte a eventos sin esperar al navegador.

## Funcionalidades

- **Panel TUI a pantalla completa (`intra` / `intra dashboard`):** Interfaz de 4 pestañas compatible con terminales transparentes (`AdaptiveColor`), banner ASCII `42`, **mapa de calor ASCII de logtime**, explorador de proyectos, vista de evaluaciones & slots y registro en eventos del campus.
- **Soporte global de campus y anillos de Holy Graph (`intra project`):** Distingue los recorridos `42next` y `42cursus` clásico en cualquier campus de 42, filtra registros disponibles según tu anillo actual del Holy Graph, abre selectores interactivos con flechas cuando no pasas argumentos, clona repositorios Vogsphere de forma segura y explica claramente los motivos de bloqueo al registrarte.
- **Planificador visual de slots y atajos rápidos (`intra slot`):** Cuadrícula interactiva de 7 días en bloques de 15 minutos (`1` alterna 1h, `2` alterna 2h, `Space` alterna 15 min) junto con comandos breves como `intra slot open 14:00-16:00`, `intra slot open +1h 2h` e `intra slot close --all`.
- **Evaluaciones entre pares (`intra eval`):** Lista evaluaciones próximas o pasadas con notas, flags y comentarios, y clona los repositorios Vogsphere a evaluar.
- **Eventos del campus (`intra event`):** Explora eventos filtrados por tu cursus, consulta plazas y gestiona tu inscripción desde la terminal.
- **Búsqueda de estudiantes y Norma 42 (`intra search`, `intra user`, `intra norm`):** Busca estudiantes por prefijo de login (global o en tu campus) y descarga/cachea el PDF oficial de la Norma 42 y los subjects de proyectos.
- **Listo para los ordenadores del campus 42 (sin `sudo`):** Genera un binario estático `CGO_ENABLED=0` en `~/.local/bin/intra`, limita las peticiones a `1.5 req/s` (por debajo del límite de `2 req/s` de la Intra), guarda caché en `~/.cache/42-cli/` y protege los tokens OAuth2 en `~/.config/42-cli/` con permisos `0600`.

## Instalación (sin `sudo`)

### Instalador de binario precompilado (Recomendado para clusters 42)

No requiere Go ni `sudo` — descarga un binario estático ligero (~10 MB) para Linux/macOS (`amd64`/`arm64`) con verificación SHA256 y lo instala en `~/.local/bin/intra`:

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Asegúrate de incluir `~/.local/bin` en tu `PATH` (`~/.zshrc` o `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### Desde el código fuente

```bash
git clone https://github.com/emreakdik/42-cli.git
cd 42-cli
make install
```

Esto compila un binario estático y lo instala en `~/.local/bin/intra` (puedes cambiar la ruta con `INSTALL_DIR=/ruta/personalizada make install`). Si Go no está instalado, `make install` descarga automáticamente el binario precompilado.

### Con Go

```bash
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

Asegúrate de que `$(go env GOPATH)/bin` esté en tu `PATH`.

## Inicio rápido (Configuración OAuth2 de Intra 42)

1. Abre [Aplicaciones OAuth de Intra 42](https://profile.intra.42.fr/oauth/applications) y crea una aplicación.
2. Configura **Redirect URI** como `http://localhost:8080/callback`.
3. Inicia sesión desde tu terminal:

```bash
intra auth login
```

Introduce tu Client UID y Client Secret cuando se te soliciten (se guardan localmente con permisos `0600`). Tu navegador se abrirá para autorizar los permisos `public`, `projects` y `profile`.

Otros comandos de sesión:

```bash
intra auth status --verify   # Comprobar configuración guardada y verificar el token
intra auth logout            # Eliminar tokens guardados (--all también elimina la config)
```

## Referencia de comandos

### Panel TUI

```bash
intra                        # Abrir el panel TUI a pantalla completa (terminal interactiva)
intra dashboard              # Subcomando explícito (alias: ui, tui)
```

### Perfil y búsqueda de estudiantes

```bash
intra me                     # Mostrar tu perfil, logtime, barra de nivel, evals y skills
intra user <login>           # Ver el perfil de otro estudiante de 42
intra search <consulta>      # Buscar por prefijo de login (-c campus, -l lista estática)
```

### Proyectos y Norma 42

```bash
intra project list           # Listar proyectos inscritos (--status active|finished, --all)
intra project next           # Listar proyectos disponibles en tu campus y anillo Holy Graph
intra project info [slug]    # Ver descripción, XP y repositorio Vogsphere
intra project clone [slug]   # Clonar tu repositorio Vogsphere (-p solo imprime la URL)
intra project register [slug]   # Registrarse en un proyecto de tu anillo (--open como respaldo)
intra project unregister [slug] # Cancelar registro en un proyecto activo (-y omite confirmación)
intra project retry [slug]   # Reintentar un proyecto finalizado
intra project subject [slug] # Abrir o descargar el PDF del subject
intra project open [slug]    # Abrir la página del proyecto en Intra 42
intra norm                   # Descargar y abrir el PDF oficial de la Norma 42 (--lang fr)
```

### Evaluaciones

```bash
intra eval list              # Listar próximas evaluaciones
intra eval list --history    # Listar evaluaciones pasadas con notas, flags y comentarios
intra eval clone [id|nombre] # Clonar el repositorio Vogsphere de una próxima evaluación
```

### Slots de evaluación

```bash
intra slot                   # Abrir el planificador visual de 7 días
intra slot list              # Listar próximos slots agrupados en bloques (--raw para IDs de 15m)
intra slot available [proy]  # Ver slots abiertos para un proyecto activo
intra slot open 14:00-16:00  # Abrir una franja horaria (pasa a mañana si la hora ya pasó)
intra slot open +1h 2h       # Abrir 2h empezando dentro de 1h (alineado a 15 min)
intra slot open tom 15:00-17:00 # Abrir slots para mañana
intra slot close             # Abrir el planificador enfocado en tus slots existentes
intra slot close 14:00-16:00 # Cerrar slots libres en un rango horario
intra slot close --all -y    # Cerrar todos los slots libres futuros
```

### Eventos del campus

```bash
intra event list             # Listar eventos del campus y cursus (--mine, --all)
intra event info [evento]    # Ver horario, plazas, ubicación y descripción
intra event register [evento]   # Registrarse en un próximo evento del campus
intra event unregister [evento] # Cancelar tu registro en un evento (-y omite confirmación)
```

### Mapa de Clusters

```bash
intra cluster                # Abrir el mapa interactivo de clusters (alias: clusters, cl, map)
intra cluster <login>        # Resaltar y saltar a un estudiante activo (--find)
intra cluster -c k1          # Enfocar o filtrar un cluster específico (ej. k1, c2)
intra cluster --plain        # Imprimir cajas estáticas ajustadas al terminal (--no-tui)
```

### Caché y flags globales

```bash
intra cache clear            # Limpiar las respuestas cacheadas en ~/.cache/42-cli
```

Flags globales disponibles en todos los comandos:
- `--no-cache` — Omitir la caché local
- `--json` — Salida JSON sin formato donde esté soportado
- `--debug` — Mostrar detalles técnicos si ocurre un error

## Atajos de teclado del TUI

| Tecla | Acción |
| --- | --- |
| `1`–`4` / `Tab` / `←` `→` | Cambiar entre Perfil, Proyectos, Evals & Slots y Eventos |
| `↑` `↓` / `j` `k` | Mover selección o desplazarse |
| `/` | Búsqueda en vivo (pestañas Proyectos y Eventos) |
| `f` | Cambiar filtro de proyectos (`All` / `Active` / `Finished`) |
| `h` | Alternar evaluaciones próximas / historial |
| `Enter` / `Space` | Registrarse o cancelar registro en el evento seleccionado |
| `o` | Abrir perfil, proyecto o evento activo en el navegador |
| `r` | Actualizar pestaña actual |
| `?` | Mostrar / ocultar ayuda de teclado |
| `q` / `Ctrl+C` | Salir |

Dentro del planificador `intra slot`: `Space` alterna 15 min, `1` alterna 1h, `2` alterna 2h, `←`/`→` cambia de día, `Enter`/`s` guarda cambios, `Esc`/`q` cancela.

## Proyectos relacionados

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Una shell de práctica diseñada para ayudarte a preparar mejor los exámenes de 42.

## Contribuir

Las contribuciones, reportes de errores y traducciones son bienvenidos. No dudes en abrir un issue o enviar una pull request.

## Autor

Creado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licencia

Copyright (c) 2026 Emre Akdik — Todos los derechos reservados. Se permite el uso personal, no comercial y las Pull Requests a este repositorio; queda prohibida la redistribución, el cambio de marca y el uso comercial sin permiso por escrito. Consulta [LICENSE](../../LICENSE) para más detalles.
