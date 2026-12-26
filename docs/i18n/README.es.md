[English](../../README.md) | [Türkçe](README.tr.md) | [Français](README.fr.md) | **Español** | [Português](README.pt.md)

# 42-cli

`42-cli` trae la **Intra de 42 School** directamente a tu terminal mediante el comando `intra`. Ya sea que quieras ver los clusters de tu campus, encontrar compañeros para un proyecto grupal, gestionar slots de evaluación o clonar un repositorio de Vogsphere, todo está a un comando corto de distancia — sin saltar entre pestañas del navegador.

> *`42-cli` es un proyecto comunitario no oficial hecho por estudiantes y no está afiliado ni mantenido por 42 School.*

---

## Inicio rápido

### 1. Instalar (Sin `sudo`)

Funciona directamente en los equipos de los clusters de 42 (Linux y macOS, `amd64`/`arm64`):

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Asegúrate de incluir `~/.local/bin` en tu `PATH` (`~/.zshrc` o `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Otras opciones de instalación (desde el código fuente o con Go)</summary>

```bash
# Desde el código fuente
git clone https://github.com/emreakdik/42-cli.git && cd 42-cli && make install

# O con Go
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

</details>

### 2. Iniciar sesión (Un clic)

```bash
intra auth login
```

Tu navegador abrirá 42 Intra para aprobar el acceso — sin necesidad de crear una aplicación OAuth manualmente. Tus tokens se guardan localmente con permisos `0600`.

> ¿Prefieres usar tu propia aplicación OAuth de 42? Ejecuta `intra auth login --custom` cuando quieras.

---

## Lo más destacado

- **Panel TUI a pantalla completa (`intra`):** Un espacio limpio de 6 pestañas con tu perfil y mapa de calor ASCII de logtime, proyectos, evaluaciones y slots, eventos del campus, mapa de clusters en vivo y chat del campus.
- **Mapa de clusters en vivo (`intra cluster`):** Mira quién está conectado y en qué puesto de tu campus. Se adapta automáticamente al tamaño de tu terminal, resalta tu puesto y a tus amigos, muestra tarjetas detalladas con `Enter` y abre perfiles en Intra con `o`.
- **Chat del campus y mensajes privados (`intra chat`):** Una sala opcional por campus mensajes uno a uno y salas para los proyectos en los que estás inscrito, con bloqueo y denuncia integrados. Pulsa `c` sobre un estudiante en el mapa de clusters o en el buscador de compañeros para escribirle; lo recibirá si también se ha unido al chat. Pulsa `c` sobre un proyecto (o `p` en el buscador de compañeros) para abrir su sala. Los mensajes de la sala del campus se borran a las 24 horas; los de salas de proyecto y los privados, a los 7 días. Nada está cifrado de extremo a extremo. Requiere inicio de sesión con un clic.
- **Buscador de compañeros (`intra peers`):** ¿Buscas equipo para un proyecto grupal? Lista a los estudiantes de tu campus inscritos en el mismo proyecto que siguen buscando equipo o tienen un equipo abierto — mostrando primero a quienes están sentados ahora en el cluster. Pulsa `Enter` para ver el perfil o `o` para abrirlo en Intra.
- **Proyectos, Holy Graph y Norma 42 (`intra project`, `intra norm`):** Consulta tus proyectos activos, descubre qué sigue en tu anillo del Holy Graph (`42next` y `42cursus`), clona repositorios Vogsphere, abre enunciados y el PDF oficial de la Norma 42.
- **Planificador visual de slots y evaluaciones (`intra slot`, `intra eval`):** Abre o cierra slots en una cuadrícula interactiva de 7 días — o usa atajos como `intra slot open +1h 2h` — y clona repos de evaluación en un paso.
- **Eventos del campus y búsqueda (`intra event`, `intra search`, `intra me`):** Apúntate a eventos del campus, revisa tu perfil o busca compañeros por prefijo de login.
- **Pensado para clusters y autoactualizable (`intra update`, `intra lang`):** Binario estático único, reintentos inteligentes con indicador de carga suave cuando Intra va lento, actualización automática verificada con SHA256 y 5 idiomas (`en`, `tr`, `fr`, `es`, `pt`).

---

## Referencia de comandos

### Panel TUI
```bash
intra                           # Iniciar el panel TUI interactivo de 6 pestañas
intra dashboard                 # Comando explícito (alias: ui, tui)
intra chat                      # Abrir la sala de chat del campus
intra chat <login>              # Escribir a un estudiante de tu campus
intra chat -p minishell         # Abrir la sala de un proyecto en el que estás inscrito
```

### Mapa de clusters
```bash
intra cluster                   # Abrir el mapa interactivo de clusters (alias: cl, map)
intra cluster <login>           # Resaltar y saltar directamente a un estudiante conectado
intra cluster -c k1             # Enfocar o filtrar un cluster específico
intra cluster --plain           # Imprimir un mapa estático sin TUI
```

### Peer Finder (Proyectos en grupo)
```bash
intra peers                     # Detectar tu proyecto grupal activo y buscar compañeros
intra peers minishell           # Buscar compañeros en tu campus para un proyecto específico
intra peers minishell --online  # Mostrar solo candidatos sentados ahora en el cluster
intra peers --solo-only         # Mostrar solo estudiantes que aún no tienen equipo
intra peers --plain             # Imprimir lista estática sin vista interactiva
```
*(También disponible como `intra project peers [proyecto]` o `intra pf [proyecto]`.)*

### Proyectos y Norma 42
```bash
intra project list              # Listar tus proyectos activos y terminados
intra project next              # Ver proyectos disponibles en tu anillo del Holy Graph
intra project info [slug]       # Ver XP, descripción, objetivos y repo del equipo
intra project clone [slug]      # Clonar tu repositorio Vogsphere (-p muestra solo la URL)
intra project register [slug]   # Registrarse en un proyecto (o unregister / retry)
intra project subject [slug]    # Descargar y abrir el PDF del enunciado
intra norm                      # Descargar y abrir el PDF oficial de la Norma 42 (--lang fr)
```

### Slots y evaluaciones
```bash
intra slot                      # Abrir el planificador visual interactivo de 7 días
intra slot open +1h 2h          # Abrir 2h de slots empezando en 1h
intra slot open 14:00-16:00     # Abrir un rango horario
intra slot close --all -y       # Cerrar todos los slots libres futuros
intra eval list                 # Listar evaluaciones próximas (--history para historial)
intra eval clone [id|nombre]    # Clonar el repo de una evaluación próxima
```

### Eventos del campus
```bash
intra event list                # Listar próximos eventos del campus (--mine, --all)
intra event register [evento]   # Inscribirse en un evento del campus
intra event unregister [evento] # Cancelar tu registro (-y omite confirmación)
```

### Perfil y búsqueda
```bash
intra me                        # Ver tu perfil, logtime, nivel, evaluaciones y habilidades
intra user <login>              # Inspeccionar el perfil de otro estudiante
intra search <consulta>         # Buscar estudiantes por prefijo de login (-c campus)
```

### Ajustes, actualizaciones y flags globales
```bash
intra update                    # Comprobar e instalar la última versión (--check, -y)
intra lang                      # Elegir idioma de visualización (en, tr, fr, es, pt)
intra auth status --verify      # Comprobar el estado de la sesión guardada
intra auth logout               # Cerrar sesión (--all borra también la configuración)
intra cache clear               # Limpiar caché local de la API (~/.cache/42-cli)
```

Flags globales disponibles en todos los comandos: `--no-cache` · `--json` · `--debug`

---

## Atajos de teclado del TUI

| Tecla | Acción |
| :--- | :--- |
| `Tab` / `1`–`6` | Cambiar entre Perfil, Proyectos, Evals & Slots, Eventos, Clusters y Chat |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | Navegar listas, desplazar o moverse por la cuadrícula del cluster |
| `PgUp` / `PgDn` / `[` `]` | Cambiar de sub-cluster en la pestaña Clusters |
| `z` / `+` `-` | Cambiar densidad del cluster (`auto`, `normal`, `compact`, `mini`, `micro`) |
| `m` / `Home` | Ir directo a tu puesto en la pestaña Clusters |
| `/` · `f` · `h` | Buscar (Proyectos/Eventos) · Filtrar proyectos · Historial de evals |
| `Enter` | Ver perfil (Clusters/Peers) o inscribirse/cancelar evento |
| `c` | Escribir al estudiante seleccionado (Clusters/Peers) o abrir la sala del proyecto seleccionado (Proyectos) |
| `Esc` | Chat: lista de chats. Escribe para buscar una persona o un proyecto; desbloquear y salir también están aquí |
| `↑` → `Enter` | Chat: elegir un mensaje y escribir a su autor, bloquear, denunciar o borrar el tuyo. Escribe `@login` para mencionar a alguien |
| `o` | Abrir perfil, proyecto, evento o estudiante en tu navegador |
| `r` | Actualizar la vista actual |
| `?` · `q` | Ayuda · Salir |

---

## Contribuir

Comentarios, reportes de errores, ideas y traducciones son siempre bienvenidos — abre un issue o envía un pull request.

## Autor

Creado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licencia

Copyright (c) 2026 Emre Akdik — Todos los derechos reservados. Se permite el uso personal no comercial y enviar Pull Requests a este repositorio; queda prohibida la redistribución, el cambio de marca y el uso comercial sin permiso por escrito. Consulta [LICENSE](../../LICENSE).
