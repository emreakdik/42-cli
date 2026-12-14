[English](../../README.md) | [Türkçe](./README.tr.md) | [Français](./README.fr.md) | [Español](./README.es.md) | **Português**

# 42-cli

`42-cli` leva a **Intra da 42** para o seu terminal através do comando `intra`. Inspirado no `gh`, ele combina comandos CLI rápidos com um painel interativo ASCII/TUI para gerenciar projetos, repositórios, avaliações e informações do perfil sem depender do navegador.

> **Status:** Em desenvolvimento — fase inicial.

## Funcionalidades planejadas

- **Painel interativo ASCII/TUI:** Visualize seu perfil da Intra, nível, skills, wallet, pontos de avaliação, localização no campus e estatísticas de logtime em uma única tela.
- **Gestão de projetos:** Liste seus projetos, veja inscrições disponíveis, inscreva-se, cancele inscrições, tente novamente (retry) e clone repositórios do Vogsphere.
- **Acesso à documentação:** Baixe ou abra os PDFs dos subjects dos projetos e o PDF da Norm 42 diretamente pelo terminal.
- **Avaliações e slots:** Acompanhe avaliações agendadas, clone repositórios para avaliar e liste, crie ou remova slots de avaliação.
- **Eventos do campus:** Explore os próximos eventos do campus e faça ou cancele sua inscrição pelo terminal.

## Uso planejado

```bash
intra                         # Abrir o painel TUI interativo
intra auth login              # Autenticar com a Intra 42 (OAuth2)
intra me                      # Ver o resumo do seu perfil
intra project list            # Listar seus projetos e status
intra project register libft  # Inscrever-se em um projeto
intra project clone libft     # Clonar seu repositório Vogsphere
intra project subject libft   # Baixar/abrir o PDF do subject do projeto
intra norm                    # Abrir o PDF da Norm 42
intra eval list               # Mostrar próximas avaliações
intra slot list               # Gerenciar slots de avaliação
```

## Projetos relacionados

- **[42ExamPractice](https://github.com/emreakdik/42ExamPractice)** — Um shell de prática feito para ajudar você a se preparar melhor para os exames da 42.

## Contribuição

Contribuições, relatos de bugs e traduções são bem-vindos. Sinta-se à vontade para abrir uma issue ou enviar um pull request.

## Autor

Criado por **[Emre Akdik](https://github.com/emreakdik)** (`@emreakdik`).

## Licença

Copyright (c) 2026 Emre Akdik — Todos os direitos reservados. O uso pessoal não comercial e o envio de Pull Requests para este repositório são permitidos; redistribuição, republicação sob outro nome e uso comercial são proibidos sem permissão por escrito. Consulte [LICENSE](../../LICENSE) para todos os detalhes.
