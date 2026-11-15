# Echo

**Veredito:** NÃO EXISTE SEPARADO — vive na camada de view
**Nome Arandu:** —

## O que o Laravel faz

Biblioteca JavaScript cliente que assina canais e escuta eventos do broadcasting.

## Decisão

Não é projeto. Se o `uirapuru` existir, o cliente vive na camada de view.

## Por quê

O Echo existe porque o front do Laravel é JavaScript e precisa de um cliente JS.

No Arandu a interatividade é a biblioteca antiga, e o cliente de SSE e WebSocket é uma extensão da biblioteca antiga mais um atributo no template. Não há biblioteca JS nossa a distribuir — e não ter é justamente o pitch da stack.

Empacotar isso separado criaria uma dependência npm no ecossistema, que é exatamente o que a escolha de Go e da biblioteca antiga evita.

## O que conteria, se existir

Um componente em `resources/views/components/` que conecta e re-renderiza o fragmento.

## Gatilho para construir

Junto com o `uirapuru`, se ele existir.

## Alternativa enquanto não existe

Extensão SSE da biblioteca antiga.
