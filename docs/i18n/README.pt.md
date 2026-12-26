[English](../../README.md) | [Türkçe](README.tr.md) | [Français](README.fr.md) | [Español](README.es.md) | **Português**

# 42-cli

O `42-cli` traz a **Intra da 42 School** direto para o seu terminal com o comando `intra`. Seja para ver os clusters do seu campus, encontrar colegas para um projeto em grupo, gerenciar slots de avaliação ou clonar um repositório Vogsphere, tudo fica a um comando curto de distância — sem alternar entre abas do navegador.

> *O `42-cli` é um projeto comunitário não oficial feito por estudantes e não é afiliado nem mantido pela 42 School.*

---

## Início rápido

### 1. Instalar (Sem `sudo`)

Funciona direto nas máquinas dos clusters da 42 (Linux e macOS, `amd64`/`arm64`):

```bash
curl -fsSL https://raw.githubusercontent.com/emreakdik/42-cli/main/scripts/install.sh | sh
```

Garanta que `~/.local/bin` esteja no seu `PATH` (`~/.zshrc` ou `~/.bashrc`):

```bash
export PATH="$HOME/.local/bin:$PATH"
```

<details>
<summary>Outras opções de instalação (do código-fonte ou com Go)</summary>

```bash
# A partir do código-fonte
git clone https://github.com/emreakdik/42-cli.git && cd 42-cli && make install

# Ou com Go
go install github.com/emreakdik/42-cli/cmd/intra@latest
```

</details>

### 2. Entrar (Um clique)

```bash
intra auth login
```

Seu navegador abre a Intra 42 para aprovar o acesso — sem precisar criar manualmente um aplicativo OAuth. Seus tokens ficam salvos localmente com permissões `0600`.

> Prefere usar seu próprio aplicativo OAuth da 42? Execute `intra auth login --custom` quando quiser.

---

## Destaques

- **Painel TUI em tela cheia (`intra`):** Uma interface limpa de 6 abas com seu perfil e mapa de calor ASCII de logtime, projetos, avaliações e slots, eventos do campus, mapa de clusters ao vivo e chat do campus.
- **Mapa de clusters ao vivo (`intra cluster`):** Veja quem está sentado em cada máquina do seu campus. Ajusta-se automaticamente ao tamanho do terminal, destaca sua mesa e colegas buscados, exibe cartões de perfil com `Enter` e abre na Intra com `o`.
- **Chat do campus e mensagens diretas (`intra chat`):** Uma sala opcional por campus mensagens individuais e salas para os projetos em que você está inscrito, com bloqueio e denúncia integrados. Pressione `c` sobre um estudante no mapa de clusters ou no localizador de colegas para escrever; ele recebe se também tiver entrado no chat. Pressione `c` sobre um projeto (ou `p` no localizador de colegas) para abrir sua sala. As mensagens da sala do campus são apagadas após 24 horas; as de salas de projeto e as diretas, após 7 dias. Nada tem criptografia de ponta a ponta. Requer login com um clique.
- **Localizador de colegas (`intra peers`):** Procurando dupla ou grupo? Lista estudantes do seu campus inscritos no mesmo projeto em grupo que ainda procuram equipe ou têm uma equipe aberta — com quem está no cluster agora no topo. Pressione `Enter` para ver o perfil ou `o` para abrir na Intra.
- **Projetos, Holy Graph e Norma 42 (`intra project`, `intra norm`):** Veja seus projetos ativos, descubra os próximos do seu anel do Holy Graph (`42next` e `42cursus`), clone repositórios Vogsphere, abra subjects e o PDF oficial da Norma 42.
- **Agendador visual de slots e avaliações (`intra slot`, `intra eval`):** Abra ou feche slots em uma grade interativa de 7 dias — ou use atalhos como `intra slot open +1h 2h` — e clone repositórios de avaliação em um passo.
- **Eventos do campus e busca (`intra event`, `intra search`, `intra me`):** Inscreva-se em eventos, confira seu perfil ou procure colegas por prefixo de login.
- **Feito para clusters e auto-atualizável (`intra update`, `intra lang`):** Binário estático único, retentativas inteligentes com indicador de carregamento discreto quando a Intra está lenta, atualização verificada com SHA256 e 5 idiomas (`en`, `tr`, `fr`, `es`, `pt`).

---

## Referência de comandos

### Painel TUI
```bash
intra                           # Iniciar o painel TUI interativo de 6 abas
intra dashboard                 # Comando explícito (aliases: ui, tui)
intra chat                      # Abrir a sala de chat do campus
intra chat <login>              # Enviar mensagem a um estudante do seu campus
intra chat -p minishell         # Abrir a sala de um projeto em que você está inscrito
```

### Mapa de clusters
```bash
intra cluster                   # Abrir o mapa interativo de clusters (aliases: cl, map)
intra cluster <login>           # Destacar e ir direto até um estudante conectado
intra cluster -c k1             # Focar ou filtrar um cluster específico
intra cluster --plain           # Imprimir mapa estático sem TUI
```

### Peer Finder (Projetos em grupo)
```bash
intra peers                     # Detectar seu projeto em grupo ativo e encontrar colegas
intra peers minishell           # Encontrar colegas no campus para um projeto específico
intra peers minishell --online  # Mostrar apenas candidatos sentados agora no cluster
intra peers --solo-only         # Mostrar apenas estudantes que ainda não criaram equipe
intra peers --plain             # Imprimir lista estática sem visualização interativa
```
*(Também disponível como `intra project peers [projeto]` ou `intra pf [projeto]`.)*

### Projetos e Norma 42
```bash
intra project list              # Listar seus projetos ativos e concluídos
intra project next              # Ver projetos disponíveis no seu anel do Holy Graph
intra project info [slug]       # Ver XP, descrição, objetivos e repositório
intra project clone [slug]      # Clonar seu repositório Vogsphere (-p mostra só a URL)
intra project register [slug]   # Inscrever-se em um projeto (ou unregister / retry)
intra project subject [slug]    # Baixar e abrir o PDF do subject
intra norm                      # Baixar e abrir o PDF oficial da Norma 42 (--lang fr)
```

### Slots e avaliações
```bash
intra slot                      # Abrir o agendador visual interativo de 7 dias
intra slot open +1h 2h          # Abrir 2h de slots começando em 1h
intra slot open 14:00-16:00     # Abrir uma janela de horário
intra slot close --all -y       # Fechar todos os slots livres futuros
intra eval list                 # Listar avaliações futuras (--history para histórico)
intra eval clone [id|nome]      # Clonar o repositório de uma avaliação futura
```

### Eventos do campus
```bash
intra event list                # Listar próximos eventos do campus (--mine, --all)
intra event register [evento]   # Inscrever-se em um evento do campus
intra event unregister [evento] # Cancelar sua inscrição (-y pula confirmação)
```

### Perfil e busca
```bash
intra me                        # Ver seu perfil, logtime, nível, avaliações e habilidades
intra user <login>              # Inspecionar o perfil de outro estudante
intra search <termo>            # Buscar estudantes por prefixo de login (-c campus)
```

### Configurações, atualizações e flags globais
```bash
intra update                    # Verificar e instalar a última versão (--check, -y)
intra lang                      # Escolher idioma de exibição (en, tr, fr, es, pt)
intra auth status --verify      # Verificar status da sessão salva
intra auth logout               # Sair (--all remove também a configuração)
intra cache clear               # Limpar cache local da API (~/.cache/42-cli)
```

Flags globais disponíveis em todos os comandos: `--no-cache` · `--json` · `--debug`

---

## Atalhos de teclado do TUI

| Tecla | Ação |
| :--- | :--- |
| `Tab` / `1`–`6` | Alternar entre Perfil, Projetos, Aval. & Slots, Eventos, Clusters e Chat |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | Navegar listas, rolar ou mover pela grade do cluster |
| `PgUp` / `PgDn` / `[` `]` | Trocar de sub-cluster na aba Clusters |
| `z` / `+` `-` | Alternar densidade do cluster (`auto`, `normal`, `compact`, `mini`, `micro`) |
| `m` / `Home` | Ir direto para sua mesa na aba Clusters |
| `/` · `f` · `h` | Buscar (Projetos/Eventos) · Filtrar projetos · Histórico de avaliações |
| `Enter` | Ver perfil (Clusters/Peers) ou inscrever-se/sair do evento |
| `c` | Escrever ao estudante selecionado (Clusters/Peers) ou abrir a sala do projeto selecionado (Projetos) |
| `Esc` | Chat: lista de chats. Digite para achar uma pessoa ou projeto; desbloquear e sair também ficam aqui |
| `↑` → `Enter` | Chat: escolher uma mensagem e escrever ao autor, bloquear, denunciar ou apagar a sua. Escreva `@login` para mencionar alguém |
| `o` | Abrir perfil, projeto, evento ou estudante no navegador |
| `r` | Atualizar a visualização atual |
| `?` · `q` | Ajuda · Sair |

---

## Contribuir

Sugestões, relatos de bugs, ideias e traduções são sempre bem-vindos — fique à vontade para abrir uma issue ou enviar um pull request.

## Autor

Criado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licença

Copyright (c) 2026 Emre Akdik — Todos os direitos reservados. Uso pessoal não comercial e Pull Requests para este repositório são permitidos; redistribuição, alteração de marca e uso comercial são proibidos sem permissão por escrito. Veja [LICENSE](../../LICENSE).
