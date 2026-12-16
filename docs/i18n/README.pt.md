[English](../../README.md) | [Türkçe](./README.tr.md) | [Français](./README.fr.md) | [Español](./README.es.md) | **Português**

# 42-cli

`42-cli` leva a **Intra da 42** para o seu terminal através do comando `intra`. Inspirado no `gh`, ele combina comandos CLI rápidos com um painel interativo ASCII/TUI em tela cheia para consultar seu perfil, gerenciar projetos do campus, abrir/fechar slots de avaliação, clonar repositórios Vogsphere e participar de eventos sem esperar o navegador.

## Funcionalidades

- **Painel TUI em tela cheia (`intra` / `intra dashboard`):** Interface com 4 abas compatível com terminais transparentes (`AdaptiveColor`), banner ASCII `42`, **mapa de calor ASCII de logtime**, navegador de projetos, avaliações & slots e inscrição em eventos do campus.
- **Suporte global de campus e anéis da Holy Graph (`intra project`):** Separa as trilhas `42next` e `42cursus` clássico em qualquer campus 42, filtra projetos disponíveis para o seu anel atual da Holy Graph, abre seletores interativos pelas setas quando nenhum argumento é passado, clona repositórios Vogsphere com segurança e explica bloqueios de inscrição de forma clara.
- **Agendador visual de slots e atalhos rápidos (`intra slot`):** Grade interativa de 7 dias em blocos de 15 minutos (`1` alterna 1h, `2` alterna 2h, `Space` alterna 15 min) além de comandos diretos como `intra slot open 14:00-16:00`, `intra slot open +1h 2h` e `intra slot close --all`.
- **Avaliações entre pares (`intra eval`):** Lista avaliações futuras ou passadas com notas, flags e comentários, e clona repositórios Vogsphere para avaliar.
- **Eventos do campus (`intra event`):** Lista eventos filtrados pelo seu cursus, mostra vagas disponíveis e permite inscrever-se ou cancelar direto do terminal.
- **Busca de estudantes e Norma 42 (`intra search`, `intra user`, `intra norm`):** Busca estudantes por prefixo de login (global ou no seu campus) e baixa/armazena em cache o PDF oficial da Norma 42 e subjects de projetos.
- **Pronto para os computadores dos clusters 42 (sem `sudo`):** Gera um binário estático `CGO_ENABLED=0` em `~/.local/bin/intra`, limita requisições a `1.5 req/s` (abaixo do limite de `2 req/s` da Intra), guarda cache em `~/.cache/42-cli/` e salva tokens OAuth2 em `~/.config/42-cli/` com permissão `0600`.

## Instalação (sem `sudo`)

### Instalador de binário pré-compilado (Recomendado para clusters 42)

Não requer Go nem `sudo` — baixa um binário estático compacto (~10 MB) para Linux/macOS (`amd64`/`arm64`) com verificação SHA256 e instala em `~/.local/bin/intra`:

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Garanta que `~/.local/bin` esteja no seu `PATH` (`~/.zshrc` ou `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### A partir do código-fonte

```bash
git clone https://github.com/emreakdik/42-cli.git
cd 42-cli
make install
```

Isso compila um binário estático e instala em `~/.local/bin/intra` (personalizável com `INSTALL_DIR=/outro/caminho make install`). Se o Go não estiver instalado na máquina, `make install` baixa automaticamente o binário pré-compilado.

### Com Go

```bash
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

Garanta que `$(go env GOPATH)/bin` esteja no seu `PATH`.

## Início rápido (Configuração OAuth2 da Intra 42)

1. Acesse [Aplicações OAuth da Intra 42](https://profile.intra.42.fr/oauth/applications) e crie uma aplicação.
2. Defina a **Redirect URI** como `http://localhost:8080/callback`.
3. Faça login pelo terminal:

```bash
intra auth login
```

Informe seu Client UID e Client Secret quando solicitado (salvos localmente com permissão `0600`). O navegador abrirá para autorizar os escopos `public`, `projects` e `profile`.

Outros comandos de autenticação:

```bash
intra auth status --verify   # Verificar configuração salva e validar token ativo
intra auth logout            # Remover tokens salvos (--all também remove a config)
```

## Referência de comandos

### Painel TUI

```bash
intra                        # Iniciar painel TUI em tela cheia (terminal interativo)
intra dashboard              # Subcomando explícito (aliases: ui, tui)
```

### Perfil e busca de estudantes

```bash
intra me                     # Exibir perfil, logtime, barra de nível, evals e skills
intra user <login>           # Ver o perfil de outro estudante da 42
intra search <consulta>      # Buscar por prefixo de login (-c campus, -l lista estática)
```

### Projetos e Norma 42

```bash
intra project list           # Listar projetos inscritos (--status active|finished, --all)
intra project next           # Listar projetos disponíveis no seu campus e anel Holy Graph
intra project info [slug]    # Exibir descrição, XP e detalhes do repositório Vogsphere
intra project clone [slug]   # Clonar seu repositório Vogsphere (-p exibe apenas a URL)
intra project register [slug]   # Inscrever-se em um projeto do seu anel (--open alternativa web)
intra project unregister [slug] # Cancelar inscrição em projeto ativo (-y pula confirmação)
intra project retry [slug]   # Tentar novamente um projeto concluído
intra project subject [slug] # Abrir ou baixar o PDF do subject
intra project open [slug]    # Abrir a página do projeto na Intra 42
intra norm                   # Baixar e abrir o PDF oficial da Norma 42 (--lang fr)
```

### Avaliações

```bash
intra eval list              # Listar próximas avaliações
intra eval list --history    # Listar avaliações passadas com notas, flags e comentários
intra eval clone [id|nome]   # Clonar o repositório Vogsphere de uma próxima avaliação
```

### Slots de avaliação

```bash
intra slot                   # Abrir o agendador visual de 7 dias
intra slot list              # Listar próximos slots agrupados (--raw para IDs de 15 min)
intra slot available [proj]  # Ver slots abertos para um projeto ativo
intra slot open 14:00-16:00  # Abrir intervalo (avança para amanhã se o horário já passou)
intra slot open +1h 2h       # Abrir 2h a partir de 1h à frente (alinhado a 15 min)
intra slot open tom 15:00-17:00 # Abrir slots para amanhã
intra slot close             # Abrir agendador focado nos seus slots existentes
intra slot close 14:00-16:00 # Fechar slots livres em um intervalo
intra slot close --all -y    # Fechar todos os slots livres futuros
```

### Eventos do campus

```bash
intra event list             # Listar eventos do campus e cursus (--mine, --all)
intra event info [evento]    # Ver horário, vagas, local e descrição do evento
intra event register [evento]   # Inscrever-se em um próximo evento do campus
intra event unregister [evento] # Cancelar sua inscrição (-y pula confirmação)
```

### Mapa de Clusters

```bash
intra cluster                # Abrir o mapa interativo de clusters (aliases: clusters, cl, map)
intra cluster <login>        # Destacar e ir direto para um estudante ativo (--find)
intra cluster -c k1          # Focar ou filtrar um cluster específico (ex. k1, c2)
intra cluster --plain        # Imprimir caixas estáticas ajustadas ao terminal (--no-tui)
```

### Cache e flags globais

```bash
intra cache clear            # Limpar respostas em cache local (~/.cache/42-cli)
```

Flags globais disponíveis em todos os comandos:
- `--no-cache` — Ignorar cache local
- `--json` — Saída JSON bruta quando suportado
- `--debug` — Exibir detalhes técnicos quando ocorrer um erro

## Atalhos de teclado do TUI

| Tecla | Ação |
| --- | --- |
| `1`–`4` / `Tab` / `←` `→` | Alternar entre Perfil, Projetos, Evals & Slots e Eventos |
| `↑` `↓` / `j` `k` | Mover seleção ou rolar |
| `/` | Busca ao vivo (abas Projetos e Eventos) |
| `f` | Alternar filtro de projetos (`All` / `Active` / `Finished`) |
| `h` | Alternar avaliações futuras / histórico |
| `Enter` / `Space` | Inscrever-se ou cancelar inscrição no evento selecionado |
| `o` | Abrir perfil, projeto ou evento ativo no navegador |
| `r` | Atualizar aba atual |
| `?` | Abrir / fechar ajuda de atalhos |
| `q` / `Ctrl+C` | Sair |

No agendador `intra slot`: `Space` alterna 15 min, `1` alterna 1h, `2` alterna 2h, `←`/`→` muda o dia, `Enter`/`s` aplica alterações, `Esc`/`q` cancela.

## Projetos relacionados

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Um shell de prática desenvolvido para ajudar você a se preparar melhor para os exames da 42.

## Contribuindo

Contribuições, relatos de bugs e traduções são sempre bem-vindos. Sinta-se à vontade para abrir uma issue ou enviar um pull request.

## Autor

Criado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licença

Copyright (c) 2026 Emre Akdik — Todos os direitos reservados. O uso pessoal, não comercial e Pull Requests para este repositório são permitidos; a redistribuição, rebranding e uso comercial são proibidos sem permissão por escrito. Veja [LICENSE](../../LICENSE) para detalhes completos.
