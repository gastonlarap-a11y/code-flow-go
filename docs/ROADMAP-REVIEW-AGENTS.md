# Plan: revisor de PR por etapas y multi-agente orquestado

## Contexto

CodeFlow ya tiene las dos bases: un revisor de PR con salida estructurada (3.15, `backend/review`,
`backend/ai`, `backend/findings`) y una vista de agentes con consolas PTY, worktrees y detección de
estado (`backend/terminal`, `frontend/src/components/agents`). Lo que falta, comparado con lo que
hoy hacen las herramientas del rubro:

- **Revisor**: es **una sola llamada al modelo** sobre el diff completo. No comprueba que un hallazgo
  cite código real, no intenta refutarlo, no reparte PR grandes, no usa el code map como contexto, no
  muestra hallazgos sobre el diff, y descartar un hallazgo solo se puede desde Ajustes.
- **Agentes**: son consolas lado a lado. No hay tareas, ni tablero, ni encadenamiento
  (planificar → implementar → revisar), ni revisión del trabajo de un agente, ni costo por tarea. El
  estado "esperando" se infiere por 1,5 s de silencio.

Objetivo: precisión (menos falsos positivos), escala (PR grandes) y orquestación real, manteniendo
nuestro estilo visual (`--cf-*`, `components/common`) y nuestra arquitectura (un paquete por
feature, `Register(r, deps)`, eventos por `bridge.Emitter`, goroutines por `safego.Go`).

Dónde vamos a ser **mejores**, no iguales:

| Tema | Lo habitual | Nuestro enfoque |
|---|---|---|
| Salida del modelo | Markdown con emojis + regex | JSON con esquema en **todas** las pasadas (ya lo tenemos; se extiende) |
| Contexto entre archivos | grafo por regex | `backend/codemap` (grafo con tipos: `impact`, `flow`) |
| Verificación | mismo modelo, texto libre | veredicto estructurado, modelo enrutable aparte (`review_verify`) |
| Hallazgos | tarjetas en un informe | además **en línea sobre el diff** y chat acotado al hallazgo |
| Arreglar con IA | escribe en la copia de trabajo | en un **worktree**, con comando de verificación y un turno de reparación |
| Orquestación | 3 modelos solapados (cadenas, equipos, tablero) | **un** modelo: tarea + pipeline; el equipo con líder es un pipeline generado |
| Planes del líder | bloques de texto parseados | JSON con esquema, validado antes de gastar un turno |
| Carreras de agentes | columnas manuales | comparación automática: checks + diff + juez IA |
| Idioma | fijo en el prompt | parámetro del contrato (por defecto español) |

Fuentes públicas consultadas: [Uber uReview](https://www.uber.com/blog/ureview/) (generar → filtrar →
validar → deduplicar, modelo evaluador distinto del generador),
[plugin code-review de Anthropic](https://claude.com/plugins/code-review) (agentes en paralelo,
umbral de confianza 80), [hooks de Claude Code](https://code.claude.com/docs/en/hooks)
(`Notification`/`Stop`), [kandev](https://github.com/kdlbs/kandev),
[emdash](https://github.com/tomascupr/emdash), [kanban-code](https://github.com/langwatch/kanban-code)
(worktree por tarea, columnas "te necesita"/"revisión", pipelines por pasos).

## Reglas que aplican a todas las fases

- Todo el plan vive en **una rama** (`feat/staged-review-and-agents`): cada fase terminada se
  commitea y se sube, y el **único PR** se abre al final, con el plan completo (decidido el
  2026-12-04). La versión se sube una vez, en ese PR.
- Todo es **feature nueva**: documento propio o sección nueva en `docs/business-rules/`, comandos en
  `newSincePort` (`backend/app/contract_test.go`), skill `new-command` para cada comando.
- Cambiar un prompt sembrado (estándar de PR, de ticket, descripción de PR) exige agregar su SHA-256
  saliente a `formerDefaults` (`backend/ai/prompts.go:109`).
- El formato de hallazgo almacenado (XLANG-001: `tipo`, `categoria`, `archivo`…) no se toca: los
  campos nuevos son **aditivos**.
- `BUG-*` abiertos no se arreglan de pasada; los dos que este plan toca van como cambio con nombre.
- Antes de escribir contra cualquier CLI externa (flags de `claude`, `codex`, hooks) → skill
  `research`, nunca de memoria.
- Cierre de cada fase: `wails3 task check` con resultados reales + skill `verify` en la app real.
- Fuera de alcance de todo el plan: llamadas de voz, app móvil, laboratorio de equipos, sub-líderes,
  SonarQube local, proveedores GitLab/Bitbucket.

---

## Parte A — Revisor de PR

### A1. Grounding determinista (sin llamadas al modelo)
*El mayor salto de precisión por el menor costo.*

> **Estado: implementada** — regla `REVIEW-041`. Verificada en la app real el 2026-12-04: revisión
> por link de un PR propio con Claude, nivel `ultra`; el motor aceptó el campo `evidence` sin rondas
> de reparación y las ubicaciones coincidieron con el código.
> Validado 2026-12-04: sin dependencias nuevas. El diff de revisión ya trae el archivo completo
> (`-U1000000`, `GIT-033`), así que ni `git show` ni `go-gitdiff` hacen falta; los bloques tocados
> salen de `blockAround`, el mismo cálculo que cita el código alrededor del cambio.
> Cambios respecto de lo planificado abajo: `replacement` pasa a A5; los descartados se informan en
> `🗒️ Notas` (la sección plegable queda para A5); la evidencia no encontrada resta 30 de confianza
> en vez de descartar de inmediato, para no castigar una cita parafraseada de un hallazgo real.
> El grounding se aplica también a `AnalyzeChanges` y a la revisión contra ticket (hecho después
> de A4, en el cierre de pendientes de la Parte A).

1. Esquema (`backend/findings/schema/review.schema.json`): campo nuevo `evidence` (una línea de
   código citada literal) y `replacement` opcional (`{line_start, line_end, code}`, máx. 8 líneas).
2. `backend/review/ground.go` (nuevo): por cada hallazgo, lee el archivo en el head (`git show
   <head>:<path>`, helper nuevo junto a `backend/git/reviewrefs.go`) y:
   - evidencia encontrada en otra línea → **reubica** `line_start/line_end`;
   - evidencia no encontrada en el archivo ni en líneas borradas del diff → baja confianza y, si cae
     bajo el umbral del nivel, **descarta** con motivo;
   - `Mayor/Menor/Info` fuera de todo hunk tocado → descarta como preexistente;
   - `replacement` fuera de rango → se anula.
3. El resultado guarda `descartados[]` con motivo; el informe los muestra plegados ("3 descartados
   por falta de evidencia") — transparencia en vez de silencio.
4. Prompt: regla de evidencia en `OUTPUT_CONTRACT_FINDINGS.txt`.
5. Docs: `07-review-pipeline.md` (regla nueva REVIEW-041+), `05-ai-engines.md` (AI-060),
   `13-cross-language-contracts.md`.
6. Tests: tabla en `ground_test.go` (reubicado, descartado, borrado, fuera de hunk, archivo fuera
   del PR); fixtures en `backend/review/testdata`.

### A2. Contrato de nivel único + pasada de verificación

> **Estado: implementada** — regla `REVIEW-042`, AI-022 actualizada.
> Validado 2026-12-04: sin dependencias nuevas; el esquema del verificador viaja por el mismo
> mecanismo que el de la revisión (`--json-schema` / `--output-schema`, AI-061), ya probado en real.
> Cambios respecto de lo planificado abajo: el contrato vive en `backend/findings/contract.go` (ahí
> se aplica el umbral) y es una tabla severidad → confianza mínima, sin `Lenses`/`Effort`, que nadie
> leía; el verificador **hereda el motor de la revisión** (incluido el override de un agente) y se
> cambia con `ai_provider_review_verify` / `{provider}_review_verify_model`; interruptor
> `review_verification=off`. El verificador nunca hace fallar una revisión.
> Hecho en A5: el interruptor (Ajustes → Revisión) y la fila «Verificación de la revisión» en el
> enrutamiento por tarea, que hereda de la revisión.
1. `backend/review/contract.go` (nuevo): `LevelContract{Lenses, Severities, MinConfidence,
   MinConfidenceBlocker, Verify []Severity, Effort, Explorable}` para `basico|completo|ultra`. Los
   `REVIEW_LEVEL_*.txt` pasan a usar marcadores (`{{MIN_CONFIDENCE}}`…) rellenados desde el
   contrato: el número del prompt y el del filtro dejan de poder divergir.
2. Verificador (`backend/review/verify.go`, `backend/ai/prompts/REVIEW_VERIFIER.txt`,
   `schema/verify.schema.json`): recibe los hallazgos graves (según `Verify`, máx. 12, más severos
   primero) con el código que los rodea e intenta **refutarlos**. Solo refuta si el código lo
   demuestra (ya manejado / premisa imposible / el código no hace eso / preexistente); en la duda,
   confirma. Salida: `[{id, verdict: "confirmed"|"refuted", reason}]`.
3. Tarea de enrutamiento nueva `review_verify` (`backend/ai/routing.go:25`) para poder usar otro
   modelo o proveedor que el generador.
4. `basico` no verifica; `completo` verifica Blocker/Crítico; `ultra` suma Mayor.
5. Tests: `verify_test.go` con motor falso (patrón de `structured_test.go`).

### A3. Contexto mejor

> **Verificado en la app real el 2026-12-04** con un PR de prueba en borrador (cerrado después) y un
> proyecto desechable sobre un clon aparte: 3 defectos plantados encontrados y confirmados por el
> verificador; `focused-test` y `leftover-debug` aportados por el pre-escaneo; `AGENTS.md` citado;
> en la re-revisión, el defecto corregido quedó `resuelto`, el otro persistió con su id, y el falso
> positivo marcado se respetó citando su motivo. Esa prueba destapó un duplicado (el modelo reportó
> el `.only` como `untested-path`), corregido con el bloque `ALREADY REPORTED` del payload.
>
> **Estado: puntos 1, 3, 4, 5 y 6 implementados** — reglas `REVIEW-043`, `REVIEW-044` y
> `REVIEW-045`. El punto 2 (radio de impacto) se hizo con A4, como `REVIEW-051`: desde el índice de
> archivos (`backend/repomap`), no desde `backend/codemap` — está siempre disponible, sin `go` ni
> `node` instalados, y responde en milisegundos con su caché.
> Re-juicio (4): cambia **una** rama de `REVIEW-028` (regla portada), con nombre y documentada: un
> hallazgo abierto que el modelo no repite queda abierto si respondió `persists`; sin veredicto,
> todo sigue igual. Además el modelo ve el `category` y el `file` anteriores, que es lo que evita
> que el mismo problema reaparezca como nuevo con otro slug. Un `persists` de un hallazgo que el
> grounding o el verificador acaban de tirar no se respeta.
> Pre-escaneo (6): conjunto propio y corto de patrones, anclados al formato de cada proveedor.
> **No se hizo el spike de gitleaks** (no se midió su peso en el binario): se descartó por diseño —
> su API de librería no promete estabilidad y la regla aquí es precisión antes que cobertura. Queda
> anotado por si más adelante se quiere medir. "Dependencias nuevas" no se reporta como hallazgo:
> no es un defecto por sí mismo y lo juzga el modelo.
> Validado 2026-12-04: sin dependencias nuevas; las convenciones se leen con `git show <sha>:<ruta>`
> en el head del PR (no del árbol de trabajo) y se inyectan siempre, porque el motor corre con
> `--setting-sources user` y nunca las cargaba. Cambios respecto de lo planificado abajo: tope de
> 6 000 caracteres y `CONTRIBUTING.md` como último candidato; solo `falso_positivo` cuenta como
> descarte (un `ignorado` era un hallazgo real); se cuenta la última revisión de cada PR, no todas;
> `Blocker` queda exento de la calibración; una revisión por enlace recibe solo la conversación.
1. **Convenciones del repo**: bloque `PROJECT CONVENTIONS` con el primero que exista de `AGENTS.md`,
   `CLAUDE.md`, `GEMINI.md`, `.github/copilot-instructions.md` (primeros 4 000 caracteres), solo
   cuando el motor no lo carga por sí mismo (nuestro argv de Claude usa `--setting-sources user`:
   confirmar en `engine_claude.go` qué carga hoy).
2. **Radio de impacto**: para los símbolos tocados, llamadores desde `backend/codemap` (`impact`),
   con presupuesto de caracteres propio. Sin code map indexado → se omite, nunca falla.
3. **Hilos abiertos del PR** (máx. 20, 500 caracteres c/u) para que "ya discutido" sea verificable;
   reutiliza `list_pr_comment_threads` (REVIEW-017).
4. **Re-juicio estructurado**: en una re-revisión, los hallazgos previos de archivos cambiados viajan
   en el prompt y el esquema exige `previous: [{id, status: "persists"|"resolved", reason}]`.
   `Reconcile` (`backend/review/reconcile.go:46`) usa ese veredicto cuando existe y cae al
   emparejamiento archivo+categoría cuando no.
5. **Memoria de descartes**: los hallazgos marcados como falso positivo a nivel repo se inyectan como
   reglas vigentes; **calibración**: categoría descartada ≥ 4 veces con tasa ≥ 50 % sube su umbral a
   85 (constantes en `contract.go`).
6. **Pre-escaneo en código** (`backend/review/prescan.go`): secretos, restos de debug, `.env`
   agregado, dependencias nuevas — hallazgos deterministas con confianza 100, sin tokens.

### A4. Fan-out para PR grandes

> **Estado: implementado** — reglas `REVIEW-050` (revisión por partes), `REVIEW-051` (declaraciones
> tocadas y quién las usa) y `REVIEW-052` (vista previa, comando `preview_pr_review`).
> Validado 2026-12-04: `errgroup.SetLimit` existe en `golang.org/x/sync` v0.25.0, pero sus
> goroutines saltarían la recuperación de pánicos de `safego.Go`; se mantiene el semáforo propio
> (canal con 4 cupos). Nada de la stdlib de Go 1.27 lo reemplaza.
> Diferencias con lo planificado, y por qué:
> - **Cierre sin llamada al modelo** (punto 5): unir informes es contabilidad; se hace en código
>   (`findings.Consolidate`) y la verificación es la de siempre, una vez sobre el informe unido.
>   Una llamada menos por revisión, y un modelo que une hallazgos los reescribe.
> - **El triaje pregunta, no decide** (punto 1): un PR solo-docs, borrador, cerrado o enorme se
>   confirma en la interfaz con sus cifras; la corrida nunca se niega por eso.
> - **Umbral para partir**: `completo` > 10 archivos o > 1 500 líneas; `ultra` > 6 o > 800. Por
>   debajo, una pasada como siempre. Si hay más archivos que los que cubren los revisores, las
>   partes crecen: ningún archivo queda sin leer.
> - **La pasada entre archivos** recibe además las líneas `-`/`+` de cada declaración tocada: el
>   índice es del checkout local, que puede no estar en la rama del PR.
> - El registro de corridas admite varias bajo un mismo id (`AI-013`), que es lo que hace que
>   «Detener» pare a todos los revisores a la vez.
>
> **Verificado con el motor real el 2026-12-04** (build en modo servidor, por el puente; PR de
> prueba en borrador de 12 archivos contra una rama base desechable, cerrado y borrado después, con
> el checkout en la rama base y no en la del PR): la vista previa dio 3 partes, pasada entre
> archivos, 5 llamadas y el aviso `draft`; la revisión tardó 59 s, encontró los tres defectos
> plantados — incluido el llamador desactualizado en un archivo que el PR no toca, que solo la
> pasada entre archivos podía ver — y el pie dijo `en 3 partes`. Esa prueba destapó un duplicado
> (el cambio de firma reportado por dos revisores con categorías distintas), corregido en
> `REVIEW_WORKER`; repetida, 4 hallazgos y ninguno repetido.
> Sin verificar: el diálogo de confirmación en pantalla, «Detener» a mitad de una revisión por
> partes con procesos reales, un PR de más de 100 archivos, `ultra`, y Windows.
1. **Plan/triage** (`backend/review/plan.go`): PR solo-docs o trivial → se avisa y no se gasta;
   borrador, cerrado o > 100 archivos / ~12 000 líneas → se pregunta antes; el resto se agrupa
   (por paquete/carpeta; `completo` 5 archivos × máx. 4 grupos, `ultra` 3 × máx. 8).
2. **Trabajadores** en paralelo (pool acotado, 4 por defecto, `safego.Go`), cada uno con su grupo y
   `REVIEW_WORKER.txt` ("solo tus archivos, verifica antes de escribir, sin resumen").
3. **Pasada entre archivos** con `REVIEW_CROSSFILE.txt`: recibe el esquema de símbolos tocados (de
   `backend/repomap`) + radio de impacto, no el código. Busca firmas cambiadas con llamadores
   desactualizados, breaking changes, tipos duplicados que divergieron, migraciones sin contraparte.
4. **Consolidación en código**: dedupe (archivo + categoría + líneas solapadas), grounding (A1),
   filtros (A2/A3), numeración.
5. **Cierre**: una llamada con el modelo barato que verifica (A2) y escribe `reviewed/good/notes`.
   Sin hallazgos ni conversación → no hay llamada de cierre.
6. PR pequeño → una sola pasada, como hoy. `ai:output` lleva el progreso por grupo.
7. **Vista previa de costo** (`preview_pr_review`): archivos, grupos, llamadas estimadas, antes de
   lanzar.

### A5. Experiencia del revisor (nuestro estilo)

> **Estado: completo** (puntos 1–6; el 6 ya estaba cerrado para GitHub por `XLANG-014`, y la mitad
> de Azure DevOps se cerró en 3.27.0 comparando el commit de origen de la última iteración — solo
> contra servidor falso, no hay organización real donde medirlo).
> Hecho: punto 2 — descartar desde la tarjeta (`REVIEW-046`), sin selector de
> alcance: un falso positivo ya cuenta para todo el repo por sí solo (`REVIEW-043`) — y el
> interruptor de verificación en Ajustes → Revisión (pendiente de A2).
> Hecho también: punto 3 — *Preguntar* en la tarjeta abre el chat con el hallazgo citado, sin enviar
> nada (`REVIEW-047`) — y punto 4 — `replacement` como texto completo de las líneas del hallazgo,
> conservado solo si el grounding demuestra que encaja; en GitHub sale como bloque `suggestion`, en
> Azure DevOps como bloque normal que dice qué líneas reemplaza (`REVIEW-048`).
> La fila de motor/modelo del verificador también está (enrutamiento por tarea).
> Hecho: punto 1 — «Ver en el diff» abre el cambio que la revisión juzgó con cada tarjeta bajo su
> línea (`REVIEW-049`, comando `get_review_run_diff`). Sobre la vista unificada propia, no Monaco:
> la app no tenía visor de diff de PR y las filas del unificado admiten notas sin zonas de vista.
> **Verificado en la app real el 2026-12-04** (motor WKWebView contra el build en modo servidor, PR
> de prueba en borrador cerrado después): «Ver en el diff» muestra cada tarjeta bajo su línea, sin
> violaciones de CSP; ignorar desde el diff deja el chip y «Reabrir»; «Preguntar» cierra el diff y
> deja el hallazgo citado en el chat sin enviarlo; una revisión real produjo un `replacement` de la
> línea exacta y GitHub aceptó el comentario con su bloque `suggestion`. Esa prueba destapó que un
> hallazgo ignorado se publicaba igual tras cambiar de pestaña; corregido (`postable`).
> Hecho: punto 5 — «Resolver con IA» sobre un hallazgo de PR, cuando el checkout está en otra rama,
> se hace en un worktree de la rama del PR (`AI-062`, `GIT-055`, comando
> `resolve_finding_in_worktree`): comando de verificación por proyecto, un único turno de
> reparación, y el resultado como un commit en una rama `agent/fix-…` que se fusiona o descarta
> desde Agentes. Ya no mueve el checkout ni se niega por tener cambios sin commitear.
> **A5 completo.** El punto 5 se verificó el 2026-12-04 por el puente con el motor real, sobre un
> clon aparte con el checkout en `main`: el arreglo quedó como un commit con la identidad de git del
> usuario en `agent/fix-…`, el checkout no cambió, la verificación pasó; con un comando que siempre
> falla hubo un único turno de reparación y el resultado se reportó como fallido. Sin ver en
> pantalla: el diálogo de confirmación y el campo de Ajustes (solo tests y typecheck).
1. **Hallazgos en línea sobre el diff** del PR (decoraciones de Monaco + tarjeta al margen).
2. **Descartar desde la tarjeta** (`FindingCard.tsx`): falso positivo / ignorar / deuda técnica,
   con alcance "este PR" o "todo el repo" (`mark_review_finding` ya existe).
3. **Chat sobre un hallazgo**: abre el chat con hallazgo + código como contexto.
4. **Sugerencia aplicable**: `replacement` → bloque ```` ```suggestion ```` en GitHub; bloque
   copiable en Azure DevOps (`backend/review/posting.go`).
5. **Arreglar con IA en worktree**: `resolve_finding_with_ai` gana modo worktree
   (`backend/git/worktree.go`) + comando de verificación del proyecto + un turno de reparación.
6. Cambio con nombre, aparte y opcional: `BUG-REVIEW-a` (publicar sin comprobar que el head sigue
   siendo el revisado) — avisar al usuario en vez de publicar a ciegas.

### A6. Prompts (transversal a A1–A5)
- `DEFAULT_PR_REVIEW_STANDARD.txt`: regla de evidencia; "un PR sin hallazgos es un resultado
  válido"; idioma como parámetro; sin números de nivel.
- Nuevos: `REVIEW_VERIFIER`, `REVIEW_WORKER`, `REVIEW_CROSSFILE`, `REVIEW_CLOSING`.
- `REVIEW_LEVEL_ULTRA.txt`: "lee el método completo; si cambia una firma, abre a quien la llama".
- `FIX_FINDING_SYSTEM_PROMPT.txt`: variante con verificación y reparación.
- Nuevo y opcional: análisis de fallo de CI (obliga a abrir archivos; no culpar al último commit por
  defecto; tres secciones fijas) y borrador de respuesta a un hilo del PR.
- `backend/review/promptcontract_test.go` cubre cada marcador y cada esquema.

> Validado 2026-12-04: sin dependencias nuevas; el idioma sigue el patrón que ya usa la directiva
> de nivel (un bloque añadido al final que manda sobre lo anterior), no un marcador dentro de un
> estándar que el usuario edita.
> **Estado: completo salvo los dos opcionales.** Hecho a lo largo de A1–A5: regla de evidencia en
> el contrato de salida, `REVIEW_VERIFIER`, `REVIEW_WORKER`, `REVIEW_CROSSFILE`, el texto de
> `ultra`, el turno de reparación del arreglo, y el estándar sin números de nivel. Hecho al
> cerrar: el estándar gana «qué hace a un hallazgo» (evidencia citable, consecuencia, y «un PR
> sin hallazgos es un resultado válido»), con su digest saliente en `formerDefaults`; **idioma de
> las revisiones** como ajuste (`REVIEW-053`: español, inglés, portugués; español no cambia ni un
> byte de lo que se envía); el contrato de marcadores (`promptmarkers_test.go`) cubre el bloque
> nuevo y los esquemas de agentes (veredicto, plan, juez) quedan atados a sus structs
> (`schemas_test.go`).
> **Cambios respecto del plan**: `REVIEW_CLOSING` no existe — el cierre se hace en código (ver
> A4); la variante del prompt de arreglo no es un archivo aparte sino el turno de reparación
> (`repairPrompt`), que cita el comando y su salida.
> **Los dos opcionales, hechos (3.25.0)**: análisis de fallo de CI (`REVIEW-054`) y respuesta a un
> hilo del PR con borrador de IA (`REVIEW-055`).
> Validado 2026-12-04: sin dependencias nuevas; REST de GitHub (check runs, estados de commit, log
> del job) y de Azure DevOps 7.1 (builds del ref de merge, timeline, logs) sobre los clientes que
> ya existían (docs.github.com/en/rest/checks/runs, learn.microsoft.com/rest/api/azure/devops/build).
> **Medido contra GitHub real**: el id del job sale de la URL del check run; el final de un log es
> limpieza del runner, así que se lee hasta la última línea `##[error]`.
> **Sin verificar**: Azure DevOps contra una organización real (solo respuestas simuladas).

---

## Parte B — Multi-agente

### B1. Estado exacto del agente
Para Gemini, OpenCode y demás CLIs con ACP, el estado sale del protocolo (ver "Validación técnica").
Para Claude: hooks de Claude Code pasados **por lanzamiento** con `--settings` (no se toca `~/.claude`):
`Notification`, `Stop`, `PermissionRequest`, `SessionStart/End` → pequeño receptor en loopback con
token por sesión (`backend/terminal/hooks.go`). Prioridad: hooks > OSC 133/9/777 > silencio (lo
actual queda de respaldo para los demás CLIs). Investigar el formato vigente con `research` antes
de implementar. Doc: `22-agent-terminals.md` (AGT-021+).

> Validado 2026-12-04 (referencia de hooks de Claude Code, CLI 2.1.336 instalada): un hook
> `"type": "http"` envía la entrada del evento por POST como JSON, admite `headers` con variables
> de entorno solo si están en `allowedEnvVars`, y un fallo de conexión o un estado no 2xx **no
> bloquea** la sesión (salvo `onFailure: "block"`), así que un receptor caído nunca detiene al
> agente. `--settings` acepta JSON en línea y se suma a los demás orígenes. La entrada trae
> `session_id`, `cwd`, `hook_event_name`; `Notification` trae `notification_type`
> (`permission_prompt`, `idle_prompt`, `agent_needs_input`…), y para saber del permiso al instante
> el evento es `PermissionRequest`. **Sin verificar aún** (leer antes de escribir código):
> `SessionStart` admite solo hooks `command` y `mcp_tool` — el arranque se toma del primer evento
> recibido o de un hook `command` —, y si `Notification`, `PermissionRequest` y `SessionEnd`
> admiten `http`; `SessionEnd` comparte un presupuesto de 1,5 s.

> **Estado: completo para Claude Code** (`AGT-021`). **Cambio respecto del plan**: nada de receptor
> en loopback. Medido el 2026-12-04, un hook `http` a `127.0.0.1` recibió `HTTP 403` sin llegar al
> receptor en una máquina cuyo Claude Code aísla la red, mientras que un hook `command` sí corrió.
> Los hooks ejecutan este mismo binario (`CodeFlow --agent-hook <carpeta>`), que escribe el evento
> — solo nombre, sesión, tipo de aviso y herramienta, nunca el prompt — en una carpeta de la
> sesión; el bucle de la sesión la lee cada 200 ms. Sin puerto, sin token, igual en todo sistema.
> Eventos pedidos: `SessionStart`, `UserPromptSubmit`, `PermissionRequest`, `Notification`, `Stop`,
> `SessionEnd`; los de herramienta se dejaron fuera (un proceso por evento, dos por llamada).
> El estado gana `exact`, `asking`, `asking_tool` y `agent_session` (el id que tomará `--resume`
> en B2). Verificado en la app real: `idle` → `running` → `waiting_input` exactos, una pregunta
> del agente → `attention` en un segundo, `/exit` → vuelve a inferirse, carpeta borrada al cerrar.
> ACP para OpenCode llegó en 3.26.0 (`AI-063`, opcional) y se quitó el 2026-12-09 (ver B2).
> **Sin medir**: Windows; un diálogo de permiso de herramienta no se provocó en la prueba real.

### B2. Tareas y tablero

> **Estado: completo** (los turnos en segundo plano llegaron con `TASK-005`). Hecho (punto 5, `AGT-022`): el agente declara su estado con
> `task_done`, `ask_user` y `notify`, tres herramientas del servidor MCP que toda consola con el
> mapa ya recibe — sirven a Claude y a Codex. Cada consola de agentes tiene su carpeta y la
> recibe en `CODEFLOW_AGENT_DIR`; una declaración es un evento más en esa carpeta. El estado gana
> `declared` y `note`; la lista muestra lo que el agente dijo. Verificado con Claude Code real:
> `task_done` → «Listo para revisar» con su resumen; `ask_user` → «te necesita» con la pregunta,
> y se mantiene al terminar el turno.
> Hecho también (puntos 1, 4 y 6, `23-agent-tasks.md`): tabla `agent_tasks`, tres comandos y el
> **Tablero** dentro de Agentes. Se guarda solo lo que debe sobrevivir a la consola (`pending`,
> `active`, `review`, `done`); «En curso» y «Te necesita» se leen de la consola en vivo. La tarjeta
> pasa sola a Revisión cuando el agente llama `task_done` y vuelve a En curso si se le responde.
> Iniciar una tarea lanza una consola (worktree propio por defecto) con el objetivo como primer
> prompt. El aviso del sistema al necesitar a la persona ya lo da la consola (AGT-012).
> Hecho (puntos 2 y 3, `TASK-005`…`TASK-008`): una tarea puede correr **en segundo plano**, sin
> consola — un turno hasta el final en su propio worktree, con el motor al que se enrutan los
> arreglos — y la tarjeta muestra lo que respondió y gastó (tokens y costo equivalente de API, de
> Claude Code). Tabla `agent_task_runs`, tres comandos, evento `agent-task:changed`, gobernador
> (6 turnos a la vez, 3 por modelo; el resto hace cola). «Continuar en una consola» retoma la
> conversación por su id. Se adelantó a B4–B6 porque es su base.
> Validado 2026-12-04: sin dependencias nuevas (SDK oficial de MCP ya en uso, sin las tres
> capacidades deprecadas; la tabla usa el `storage` propio).
> **ACP para Gemini/OpenCode — spike hecho el 2026-12-04, transporte aplazado.** Medido contra
> `opencode acp` 1.17.8 hablando el protocolo a mano (JSON-RPC por línea, `protocolVersion: 1`):
> `initialize` responde en 0,4 s y `session/new` en 1,6 s, con `loadSession`, selección de modelo
> por `configOptions` y, según su documentación, `usage_update` con costo y permisos por
> `session/request_permission`. Lo que ACP daría sobre `opencode run`, que ya corre los turnos en
> segundo plano: costo en la tarjeta, turnos de solo lectura reales (rechazando el permiso de
> escritura) y cancelación limpia. **Por qué no ahora**: (1) no se pudo verificar un turno de punta
> a punta — en la máquina de desarrollo Gemini CLI no está instalado y el modelo por defecto de
> OpenCode no responde; (2) `coder/acp-go-sdk` va en v0.20.0 con cinco versiones publicadas el
> mismo día (2026-11-18): fijarlo hoy es fijar una API que se mueve; (3) el proveedor «Gemini» de
> la app es `agy`, que no habla ACP. **Se retoma cuando** haya un motor ACP con cuenta activa
> donde probarlo y el SDK publique 1.0 — o antes sin SDK: el cliente de un turno son cuatro
> mensajes y cabe en un archivo sobre `shared/proc`.
> **Transporte hecho en 3.26.0 (AI-063), sin SDK y opcional.** Validado 2026-12-04: protocolo
> estable v1 (`protocolVersion: 1`; el modelo se elige con `session/set_config_option`, no con
> `session/set_model`, que solo existe en SDKs inestables — agentclientprotocol.com/protocol).
> Con el ajuste `agent_transport=acp` los turnos en segundo plano de OpenCode van por
> `opencode acp`: costo y tokens en la tarjeta, pasos de solo lectura que rechazan el permiso de
> escritura (y entran en modo `plan`), y `session/cancel` al detener. Apagado por defecto porque
> **sigue sin probarse un turno real con texto**: los modelos gratuitos de OpenCode exigen 1.18.0
> y la máquina tiene 1.17.8; lo medido en vivo es el saludo, la sesión, las opciones de modelo y
> el turno vacío que deja un proveedor que rechaza. Pasa a ser el camino por defecto cuando se
> verifique un turno con escritura, un permiso y un costo distinto de cero.
> **Probado en vivo el 2026-12-05 (3.26.1)** con OpenCode 1.19.6 y un modelo gratuito sobre un
> repo desechable: turno que lee, edita y responde; turno de solo lectura que deja el repo
> intacto; conversación retomada en otro proceso; detención contestada en menos de un segundo.
> La prueba corrigió tres cosas: los tokens en caché se cuentan aparte, la herramienta se
> muestra con su archivo o comando, y un contenido en lista ya no descarta la notificación.
> Lo que mostró: OpenCode no pide permiso para nada por defecto, así que lo que sostiene un
> turno de solo lectura es su modo `plan` (una regla del modo, no un sandbox). Sin medir: una
> petición de permiso y un costo distinto de cero. Sigue siendo opcional.
> **Quitado el 2026-12-09.** `opencode run --format json` ya da lo que ACP aportaba: cada
> `step_finish` trae tokens y costo, y `--agent plan` pone un turno de solo lectura en el mismo
> modo. Se borró el transporte y el ajuste `agent_transport`; esas dos cosas pasaron al camino
> `run` (AI-063). Se perdió responder permisos uno por uno (OpenCode no los pide por defecto),
> `session/cancel` al detener y la línea `▸` por herramienta en el registro.

1. Paquete nuevo `backend/agenttasks/`: tabla `agent_tasks` (objetivo, proyecto, preset, modelo,
   worktree, rama, estado, `engine_session_id`, tokens, costo, timestamps) + `agent_task_turns`.
   Patrón de `backend/review/store.go`; migración por guarda (`backend/storage/migrations.go`).
2. Dos formas de correr una tarea: **headless** por `backend/ai` (`Invocation`, `runregistry`,
   stream-json; da tokens, costo y sesión reanudable) o **consola** (lo actual). "Abrir en consola"
   retoma con `--resume <sesión>`.
3. **Gobernador** (`governor.go`): tope global de turnos headless (6) y por modelo.
4. Vista **Tablero** dentro de Agentes: Pendiente · En curso · **Te necesita** · Revisión · Hecho.
   Notificación del sistema al entrar en "Te necesita" (`backend/desktop/notify.go`).
5. Herramientas MCP para el agente en `codemap-mcp`: `task_done`, `ask_user`, `notify` — el agente
   declara su estado en vez de que lo adivinemos.
6. Doc nuevo `23-agent-tasks.md`.

### B3. Revisar el trabajo de un agente

> **Estado: completo.** Hecho (punto 3 y la entrega de vuelta del punto 1, `AGT-023`): el diálogo
> del worktree verifica el trabajo — corre el comando de verificación del proyecto en el worktree
> y lee el diff (commits y cambios sin commitear) buscando tests eliminados o saltados y chequeos
> silenciados, sin gastar tokens — y devuelve una nota al agente como su siguiente turno, con lo
> que encontró la verificación. Se abre también desde la tarjeta del tablero.
> Hecho también (resto del punto 1, `AGT-024`): comentarios por línea sobre el diff del worktree,
> que viajan al agente en el mismo mensaje que la nota.
> Hecho (punto 2, `AGT-025`): revisión IA del worktree — el análisis de cambios locales apuntado al
> checkout del agente, sin dejar fila en el historial; sus hallazgos vuelven al agente en el mensaje.
> Hecho (punto 4, `AGT-026`): entregar el trabajo como PR en borrador — push de la rama del
> worktree y el formulario de PR de siempre, sin comandos nuevos.
> Hecho (punto 5, `AGT-027`): una instantánea del checkout al empezar cada turno, en
> `refs/worktree/codeflow/turns/` (refs propias del worktree: no gastan los checkpoints del repo y
> se van con el worktree), con restauración por archivo desde el diálogo. **B3 completa.**
> Validado 2026-12-04: sin dependencias nuevas (reutiliza `git`, `shared/proc`, el comando de
> verificación de AI-062 y la instantánea de GIT-022).
> Desde aquí lo que queda del plan va en una sola rama y un único PR al final (decisión del
> 2026-12-04).

1. Pestaña **Cambios** de la tarea: diff del worktree (`WorktreeDiff`) con comentarios por línea;
   "Enviar revisión" los entrega como el siguiente turno.
2. **Revisión IA del worktree**: el pipeline de la Parte A sobre un diff local (sin PR).
3. Comando de verificación por proyecto (tests/lint) y **detector de trampas**: tests borrados o
   saltados para dejar el check en verde.
4. Entrega: fusionar (`MergeWorktree`), dejar la rama, o abrir PR en borrador (`create_pull_request`).
5. Checkpoints por turno (`refs/codeflow/checkpoints/…`) con restauración por archivo.

### B4. Pipelines
1. Un pipeline = pasos ordenados; cada paso: preset/rol, prompt, `check_command` opcional,
   `on_pass`/`on_fail` (salto), reintentos (3). Límites duros: 16 pasos, 128 despachos, presupuesto
   en tokens/USD/minutos. Pausa con `resume_at` si se agota la cuota.
2. Plantillas: *planificar → implementar → revisar*, *implementar → verificar → reparar*.
3. El paso revisor responde con esquema `{verdict: "ok"|"fix", must[], should[], nit[]}` (cada ítem
   con archivo y línea); `fix` vuelve al implementador. Se detecta el ping-pong entre dos pasos.
4. Roles incluidos (prompts cortos y editables): líder técnico, arquitecto, backend, frontend, QA,
   revisor, seguridad. Reutiliza `workspace_agents`.
5. Nota de trabajo en paralelo en el prompt cuando otro agente escribe en el mismo repo.

> Validado 2026-12-04: sin dependencias nuevas — un pipeline es una lista de pasos recorrida por un
> bucle sobre `Runner.turn` (B2), y el esquema del veredicto es una constante porque los motores
> aceptan subconjuntos distintos de JSON Schema. Se probó generarlo con `jsonschema-go` (3.27.0)
> y **se descartó**: la inferencia pierde el `enum` del veredicto y vuelve cada lista
> `["null","array"]`, que ningún motor se midió aceptando. La constante se queda, y un test
> (`schema_test.go`) usa la inferencia para avisar cuando constante y struct dejan de nombrar los
> mismos campos.
> Hecho (`TASK-009`…`TASK-011`): pasos `plan`/`work`/`review` en el worktree de la tarea, cada uno
> en su conversación; verificación del proyecto tras escribir; veredicto del revisor con esquema;
> reintentos por paso, tope de 32 turnos (no 128: cada turno cuesta del orden de un dólar),
> minutos y USD; detección de ping-pong; reanudar donde se detuvo; ocho roles, reemplazables por
> un agente del workspace con su propio modelo. Las dos plantillas están incluidas.
> Hecho después (3.27.0): pausa automática por cuota con `resume_at`, que se reanuda sola y se
> apaga en Ajustes (`TASK-016`); nota de trabajo en paralelo (punto 5); pipelines propios del
> workspace, editables desde el tablero (`TASK-017`).
> **Sin medir**: la pausa contra una cuota agotada de verdad (solo con motor falso y reloj detenido).

### B5. Carreras
Mismo objetivo a N agentes/modelos, cada uno en su worktree. Comparación automática: resultado del
comando de verificación, tamaño del diff, y un **juez IA** con esquema que ordena y justifica.
"Quedarse con este" fusiona uno y elimina los demás worktrees.

> Validado 2026-12-04: sin dependencias nuevas — un contendiente es una tarea corriente (B2/B4) y
> la carrera es solo lo que tienen en común (`agent_task_groups`).
> Hecho (`TASK-012`, `TASK-013`): 2–4 contendientes por motor y modelo, cada uno en su worktree, de
> un turno o por pipeline; comparación con verificación del proyecto, tamaño del cambio y juez con
> esquema (los intentos van por letra); «Quedarse con este» descarta worktree, rama y tarjeta de
> los demás. **Cambio respecto del plan**: el elegido **no se fusiona solo** — queda en Revisión y
> se fusiona o se entrega como PR con el flujo de siempre (una fusión en el checkout del usuario
> puede dar conflictos y es decisión suya).

### B6. Equipo con líder (última, opcional)
El líder emite un **plan con esquema** (`items[{id, role, goal, depends_on[]}]`), validado antes de
ejecutar; el planificador lo corre como grafo sobre la infraestructura de B2–B4 (un worktree por
ítem + rama de integración). Sin sub-líderes ni asesor. Solo si B4 demuestra que hace falta.

> Validado 2026-12-04: sin dependencias nuevas — una parte es una tarea corriente (B2/B4), el
> equipo es un grupo (`agent_task_groups`, como la carrera) y la integración usa la fusión que no
> toca ningún checkout (GIT-053).
> Hecho (`TASK-014`, `TASK-015`): el líder responde con esquema en un turno de solo lectura; el
> plan se valida (1–8 partes, ids únicos, dependencias existentes, sin ciclos) antes de gastar un
> turno en ninguna parte; las partes corren como grafo, cada una en un worktree creado desde la
> rama de integración `agent/team-…`, y se fusionan en ella al terminar. Un fallo o un conflicto
> detiene solo lo que depende de esa parte; un equipo detenido se continúa reintentando lo que no
> entró, sin volver a planificar. La rama de integración **no se fusiona sola** en la del usuario.
> De paso: cerrar la app a mitad de un pipeline o de un equipo lo deja detenido y reanudable (antes
> quedaba «en curso» para siempre).
> Hecho después (3.27.0): el plan del líder puede esperar a ser revisado y editado antes de
> ejecutarse (`TASK-018`); una parte que choca con lo ya integrado tiene **un** intento automático
> de resolución por su propio agente, con verificación del proyecto (`TASK-019`).

---

## Parte C — Carpetas de contexto

Al trabajar un repo, el agente necesita a veces otras carpetas: documentación de arquitectura, un
repo de plantillas, notas, un repo hermano. Hoy eso exige escribir `--add-dir` a mano en el preset y
explicar en las instrucciones para qué sirve cada una. La Parte C lo vuelve configuración del
workspace.

**Regla de la parte**: el mecanismo es general. CodeFlow no conoce ningún formato de carpeta en
particular (ni «harness», ni archivos de proyecto de una empresa): lo particular es el texto que el
usuario escribe en la configuración, nunca código.

### C1 — Carpetas de contexto del workspace (la base)
- **Dónde**: Ajustes → Consolas de agentes, junto a las instrucciones y las skills del workspace
  (mismo alcance, misma entrega). No en el code map: ese indexa el repo abierto; esto decide a qué
  más puede llegar un agente.
- **Qué se configura por carpeta**: ruta (selector de carpeta), una línea «para qué sirve / cuándo
  usarla», y un interruptor «el agente puede modificarla» (apagado por defecto).
- **Qué hace CodeFlow**: pasa cada carpeta a la consola (`--add-dir` en Claude; el equivalente de
  Codex y Gemini se valida al abrir la fase) y agrega a las instrucciones un bloque generado: la
  lista de carpetas con su «para qué», más tres reglas fijas — decide tú cuándo consultarlas; antes
  de operar en una, lee su `AGENTS.md`/`CLAUDE.md`/`README`; corre sus herramientas desde esa
  carpeta.
- **Reutiliza**: `ContextSource` / `ConsoleExtras` / `planContext` en `backend/terminal/context.go`
  (hoy ya pasa `SkillsDir` con `--add-dir`), el almacenamiento de `agent_instructions` del workspace
  y la vista previa de AGT-019.
- **Seguridad**: una carpeta de contexto nunca se indexa ni se muestra con archivos de secretos
  (`.env`, llaves, `.ssh*`); la interfaz avisa que su contenido llega al motor de IA elegido.
- **A validar en la fase**: si «solo lectura» se puede imponer de verdad (permisos por `--settings`)
  o queda como instrucción; el diálogo de confianza de `--add-dir`.

> **Validado 2026-12-05** (macOS, Claude Code 2.1.337, Codex 0.153.2): en Claude «solo lectura» se
> impone de verdad — `--add-dir` más un deny `Edit(//ruta/**)` por `--settings` deja leer la carpeta
> y rechaza crear o editar en ella; varias carpetas van en un solo `--add-dir`. Codex lee fuera de
> su carpeta sin flag y su `--add-dir` da escritura: ahí «solo lectura» queda como instrucción.
>
> **Estado: implementado** — reglas `WS-012` (carpetas y comandos), `AGT-028` (consolas, turnos en
> segundo plano y vista previa), `STORE-024` y `SEC-017`. **Cambio respecto del plan**: Gemini,
> OpenCode y Antigravity quedan fuera porque sus consolas no reciben contexto (`AGT-019`). Sin
> verificar: un turno de Codex escribiendo en una carpeta modificable, Windows, y la app real.

### C2 — El mismo contexto en la revisión y el chat
Los contextos de revisión hoy son texto libre. Se agrega que un contexto pueda apuntar a archivos de
una carpeta de contexto (rutas o patrón), leídos al revisar y con tope de tamaño, dentro del bloque
`PROJECT REVIEW CONTEXT` existente. Así la revisión juzga contra decisiones escritas fuera del repo
sin copiar y pegar.

> **Estado: implementado para la revisión** — regla `REVIEW-056`. Un contexto elige una carpeta de
> contexto y patrones (`*.md`, `decisions/*.md`); se lee en cada revisión de PR y de ticket, con
> tope por archivo, por contexto y por revisión, sin secretos ni binarios, y el editor muestra qué
> archivos entran y cuánto pesan. **El chat queda fuera**: hoy no recibe contextos de revisión
> (su pedido no los lleva), así que dárselos es un cambio aparte, no parte de esta fase.

### C3 — Abrir una consola en una carpeta de contexto
Desde una tarea o desde la lista de carpetas: abrir una consola parada en esa carpeta con un pedido
ya escrito (reutiliza la tarea inicial de AGT-020). Para carpetas con reglas y permisos propios, que
solo se activan cuando la sesión nace ahí.

> **Estado: implementado** — regla `AGT-029`. El diálogo de consola nueva ofrece las carpetas de
> contexto junto a los proyectos, y la lista de carpetas en Ajustes tiene el botón. Solo renderer:
> no hubo comando nuevo. La entrada desde la tarjeta de una tarea llega con C4.

### C4 — Paso de cierre en un pipeline
Un tipo de paso «actualizar una carpeta de contexto»: el usuario elige la carpeta y escribe la
consigna; el agente deja los cambios **sin commit** y el tablero los muestra para revisar, igual que
el trabajo de cualquier agente (`backend/agentwork/`). Nunca publica solo.

> **Estado: implementado** — regla `TASK-020`. Tipo de paso `context` en los pipelines propios: corre
> parado en la carpeta, con el objetivo y los cambios de la tarea, y lee el worktree sin poder
> editarlo. Exige carpeta modificable, repositorio git y **sin cambios pendientes**; nunca commitea.
> La tarjeta lista los archivos con sus líneas y abre una consola en la carpeta (`AGT-029`).
> **Cambio respecto del plan**: no usa `backend/agentwork/` (solo trabaja sobre worktrees del
> proyecto); la lista sale de `git.Uncommitted`. No se admite en carreras ni equipos: varias tareas
> escribirían la misma carpeta a la vez. Sin verificar: un turno real de un motor en una carpeta real.

---

## Validación técnica para Go

### Regla permanente: validar antes de implementar cada fase
Primer paso de **cada** fase, antes del contrato de alcance: validar su diseño contra el ecosistema
Go vigente con la skill `research` — solo fuentes oficiales y publicadas o actualizadas en 2026
(pkg.go.dev, notas de versión, repos oficiales). Se busca: una librería mantenida que reemplace
código propio, una API de la stdlib de Go 1.27 que lo haga innecesario, o un protocolo estándar en
vez de un parseo a medida. Resultado: una línea en el roadmap bajo la fase —
`Validado <fecha>: <decisión> (<fuente>)`. Si aparece algo mejor que lo planificado, se propone el
cambio con su porqué y se elige antes de escribir código. Una dependencia nueva exige: licencia
compatible, última publicación en 2026, `govulncheck` limpio y peso en el binario medido.

### Primera pasada (hecha el 2026-12-04)

| Tema | Hallazgo | Decisión |
|---|---|---|
| Esquemas JSON (A1, A2, B4, B6) | [`google/jsonschema-go`](https://opensource.googleblog.com/2026/01/a-json-schema-package-for-go.html) (ene-2026): valida **e infiere el esquema desde un struct de Go**. Ya está en `go.mod` como indirecta (v0.4.3, la trae el SDK de MCP) | Promoverla a directa para los esquemas **nuevos** (verificador, veredicto de revisor, plan del líder, juez): el struct es la única fuente y el esquema se genera — no pueden divergir. `review.schema.json` actual se mantiene hasta comprobar que el esquema inferido lo aceptan `--json-schema`, `--output-schema`, OpenAI y Ollama (cada uno admite un subconjunto) |
| MCP (B2) | Ya usamos el SDK oficial [`modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk) v1.9.0; la revisión 2026-07-28 del protocolo deprecó roots, sampling y logging | Sin dependencia nueva: `task_done`/`ask_user`/`notify` se agregan a `backend/codemap/mcp.go`. No usar las tres capacidades deprecadas |
| Control de agentes no-Claude (B1, B2) | **Agent Client Protocol**: estándar JSON-RPC con [registro oficial desde ene-2026](https://zed.dev/blog/acp-registry); lo hablan Gemini CLI, OpenCode, Copilot CLI, Codex y Claude (este último por adaptador). SDK Go: [`coder/acp-go-sdk`](https://github.com/coder/acp-go-sdk) v0.13.x, Apache-2.0, aún pre-1.0 | **Cambio respecto del diseño inicial**: en vez de adivinar el estado de Gemini/OpenCode por la salida, un tercer transporte `Engine` por ACP da sesión, turnos, permisos y llamadas a herramientas como eventos tipados. Claude y Codex siguen por su CLI nativa (stream-json / `exec --json`), que ya tenemos y no exige el adaptador en Node. Spike al abrir B2: fijar versión y medir arranque |
| SDK de agente de Claude en Go | No hay SDK oficial en Go (solo Python y TypeScript) | Seguir manejando el CLI por `shared/proc`; los permisos por hooks o `--permission-prompt-tool`, a confirmar en B1 |
| Parseo de diffs (A1) | [`bluekeyes/go-gitdiff`](https://github.com/bluekeyes/go-gitdiff) (MIT, activa) | Primero reutilizar lo propio (`git.BranchDiffFiles`, `ShapeForPrompt`); adoptarla solo si falta el rango del lado nuevo o las líneas borradas por hunk |
| Pre-escaneo de secretos (A3) | [`gitleaks`](https://github.com/gitleaks/gitleaks) v8 expone `detect.NewDetectorDefaultConfig` / `DetectString`, pero su API de librería no promete estabilidad y arrastra dependencias | Spike: si suma menos de ~5 MB y `govulncheck` queda limpio, usar sus reglas; si no, un conjunto propio y pequeño de patrones. No se decide a ciegas |
| Concurrencia (A4, B2) | [Go 1.27](https://go.dev/blog/go1.27) (ago-2026): perfil de fugas de goroutines, `testing/synctest`, `encoding/json/v2`, paquete `uuid` en la stdlib | Pool acotado con `safego.Go` + semáforo (un `errgroup` pelado saltaría la recuperación de pánicos). Tests del gobernador, reintentos y temporizadores con `testing/synctest` (sin `time.Sleep`). `uuid` de la stdlib para código nuevo si su API alcanza. `json/v2` **no** se adopta aquí: el cable con el renderer (`jsonwire`) es contrato |

Lo que la primera pasada **no** cerró y queda para la validación de su fase: formato vigente de
hooks y `--settings` de Claude Code (B1), `--output-schema` de Codex (A2), versión actual real de
cada librería en pkg.go.dev (los buscadores devolvieron fechas inconsistentes).

## Orden propuesto

| # | Fase | Por qué en este lugar |
|---|---|---|
| 1 | A1 Grounding | Precisión inmediata, sin costo de tokens |
| 2 | A2 Contrato + verificación | Depende del esquema de A1 |
| 3 | A3 Contexto | Independiente; mejora cada revisión |
| 4 | A5 Experiencia | Hace visible lo anterior |
| 5 | A4 Fan-out | La más grande del revisor; necesita A1–A3 |
| 6 | B1 Estado exacto | Base de todo lo de agentes |
| 7 | B2 Tareas y tablero | Modelo de datos del resto |
| 8 | B3 Revisar al agente | Reutiliza la Parte A |
| 9 | B4 Pipelines | Necesita B2 + B3 |
| 10 | B5 Carreras | Pequeña sobre B2/B3 |
| 11 | B6 Equipo con líder | Solo si hace falta |
| 12 | C1 Carpetas de contexto | Base de la Parte C; sirve sola desde el primer día |
| 13 | C2 Contexto en revisión y chat | Necesita las carpetas de C1 |
| 14 | C3 Consola en una carpeta | Pequeña sobre C1 y AGT-020 |
| 15 | C4 Paso de cierre | Necesita C1 y los pipelines de B4 |

A6 (prompts) se reparte dentro de cada fase A.

## Verificación (cada fase)

1. Tests unitarios de la fase, uno a uno mientras se itera (`go test -race ./backend/review -run X`,
   `pnpm test <archivo>`).
2. `wails3 task check` completo (go-task no está instalado; `wails3` trae el mismo runner).
3. `backend/app/contract_test.go` en verde con los comandos nuevos en `newSincePort`.
4. Skill `verify`: app real en modo servidor; para el revisor, un PR de prueba en GitHub y otro en
   Azure DevOps con un falso positivo plantado (cita inexistente) que el grounding debe descartar y
   un bug real que el verificador debe confirmar; para agentes, dos tareas en paralelo en worktrees.
5. Medición antes/después en el revisor: hallazgos, descartados por etapa, tokens y tiempo, sobre
   los mismos 3 PR.

## Paso 0 al aprobar

Hecho: este archivo es el plan, y cada fase marca aquí su estado al terminar.

Confianza: 78% — sin verificar: el formato exacto de hooks/`--settings` de Claude Code y de
`--output-schema` de Codex en sus versiones actuales; que `codemap impact` responda en tiempo útil
dentro de una revisión; cómo se aplican hoy los umbrales de nivel en el código Go (no lo leí); el
detalle de `Reconcile` y de `posting.go` frente a los campos nuevos; las versiones exactas y el peso
de `acp-go-sdk`, `gitleaks` y `go-gitdiff` (la validación web fue de una pasada, sin abrir
pkg.go.dev); que los esquemas inferidos por `jsonschema-go` los acepte cada motor.
