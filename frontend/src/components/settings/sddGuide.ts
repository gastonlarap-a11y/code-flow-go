/**
 * Static, read-only manual for the SDD / Harness section — a wiki that explains what SDD and a
 * harness are, what this section lets you do, and how to configure it. Not editable and not stored
 * per workspace; it's orientation content, picked by the app's language.
 */

export const SDD_GUIDE_ES = `# SDD y Harness — Manual

Esta es una guía de lectura para entender qué son **SDD** y **harness**, qué puedes hacer con esta sección y cómo configurarla. No es un proceso obligatorio ni algo para imponer a un equipo — es orientación.

## ¿Qué es SDD?

**SDD (Spec-Driven Development)** = "desarrollo guiado por especificaciones". La idea: **antes de programar, escribes una especificación (spec)** de lo que se va a hacer. Luego el código **implementa** esa spec y la revisión **valida** contra ella.

En vez de "programar y ver qué sale", defines primero *qué* se resuelve y *cómo se verifica*, y recién después ejecutas. Reduce retrabajo y ambigüedad.

## ¿Qué es un harness?

Un **harness** (arnés) es el conjunto de **roles + reglas + etapas** que orquesta *cómo* se trabaja, de forma repetible. Hace explícito el proceso: en lugar de depender de la memoria de cada quien, el flujo queda escrito y es reproducible.

Un harness típico combina:
- **Roles/agentes** — quién hace qué (y con qué modelo de IA).
- **Etapas** — por qué fases pasa el trabajo.
- **Reglas** — invariantes que no se rompen.

## ¿Para qué sirve esta sección?

Aquí **defines tu propio SDD/harness** en la app: los **agentes** (roles con su modelo y su prompt) y las **etapas** de tu flujo. Todo lo configuras tú — **nada viene prearmado**.

Tiene dos pestañas de configuración:

### 🧑‍💻 Agentes
Cada agente es un **rol** de tu proceso, con:
- **Nombre** (p. ej. \`spec-author\`, \`implementer\`, \`reviewer\`).
- **Rol** — a cuál de los roles del tablero reemplaza: desarrollador, backend, frontend, QA, arquitecto, revisor, seguridad o líder. «Sin rol» es un agente que ningún pipeline usa.
- **Modelo** — qué modelo de IA usa ese rol.
- **Prompt** — instrucciones propias del rol. **Sin prompt, el agente no reemplaza a nadie.**
- **On/off** — para activarlo o no.

**Qué hace un agente con rol:** cuando un paso de un pipeline del tablero de Agentes pide ese rol, se usa **tu** agente —su prompt, su motor y su modelo— en vez del rol que trae la app. Si dos agentes activos tienen el mismo rol, manda el primero de la lista.

Consejo: **asigna el modelo según cuánto razonamiento pide el rol.** Diseñar una spec pide un modelo fuerte; mover estados o tareas mecánicas, uno más liviano y barato.

### 🔀 Etapas
Las **fases** por las que pasa una tarea, una por línea. Por ejemplo:

\`\`\`
Intake
Spec
Implementar
Review
Done
\`\`\`

Son tu plano del proceso, para leer: **no se ejecutan**. Los pasos que sí corren se definen en la vista **Agentes → Pipelines**.

## Cómo configurarlo (paso a paso)

1. Ve a la pestaña **Agentes** y agrega los roles de tu proceso. A cada uno elígele su **rol**, su **modelo** y escríbele su **prompt**.
2. En la vista **Agentes → Pipelines** arma los pasos (planificar, escribir, revisar, actualizar una carpeta de contexto) y dile a cada uno qué rol lo hace.
3. En **Ajustes → Consolas de agentes** escribe las instrucciones del workspace y registra sus carpetas de contexto: las reciben tanto las consolas como las tareas en segundo plano.
4. Si quieres, anota en **Etapas** las fases de tu flujo, **una por línea**.

## Buenas prácticas (breve)

- **Specs claras:** objetivo, alcance (y fuera de alcance), criterios de aceptación e invariantes.
- **Revisa con otro rol:** quien implementa no se auto-aprueba.
- **Ante la duda, pregunta:** no asumas requisitos ambiguos.
- **Modelo acorde al rol:** razonamiento alto → modelo capaz; mecánico → modelo liviano.
- **Un solo lugar de verdad** para el estado de cada tarea, y muévelo apenas cambia la realidad.

## Qué opera y qué no

- **Agentes con rol y prompt: operan.** Son quienes ejecutan los pasos de los pipelines del tablero de Agentes.
- **Etapas: no operan.** Son texto de referencia.
- Las revisiones de PR, el chat y «Corregir con IA» **no** usan estos agentes: tienen sus propios ajustes.
`;

export const SDD_GUIDE_EN = `# SDD & Harness — Manual

A read-only guide to understand what **SDD** and a **harness** are, what this section lets you do, and how to configure it. It's orientation, not a mandatory process.

## What is SDD?

**SDD (Spec-Driven Development)** means: **before writing code, you write a specification (spec)** of what will be done. Then the code **implements** that spec and the review **validates** against it.

Instead of "code and see what happens", you first define *what* is being solved and *how it's verified*, then execute. Less rework, less ambiguity.

## What is a harness?

A **harness** is the set of **roles + rules + stages** that orchestrates *how* work happens, repeatably. It makes the process explicit: instead of relying on everyone's memory, the flow is written down and reproducible.

A typical harness combines:
- **Roles/agents** — who does what (and with which AI model).
- **Stages** — the phases work moves through.
- **Rules** — invariants that don't get broken.

## What is this section for?

Here you **define your own SDD/harness** in the app: the **agents** (roles with their model and prompt) and the **stages** of your flow. You configure everything — **nothing is preset**.

It has two configuration tabs:

### 🧑‍💻 Agents
Each agent is a **role** in your process, with:
- **Name** (e.g. \`spec-author\`, \`implementer\`, \`reviewer\`).
- **Role** — which of the board's roles it stands in for: developer, backend, frontend, QA, architect, reviewer, security or lead. "No role" is an agent no pipeline uses.
- **Model** — which AI model that role uses.
- **Prompt** — its own instructions. **With no prompt, the agent stands in for nobody.**
- **On/off** — enable it or not.

**What an agent with a role does:** when a step of a pipeline on the Agents board asks for that role, **your** agent is used — its prompt, engine and model — instead of the one the app ships. When two enabled agents share a role, the first in the list wins.

Tip: **pick the model by how much reasoning the role needs.** Designing a spec wants a strong model; moving statuses or mechanical work, a lighter, cheaper one.

### 🔀 Stages
The **phases** a task moves through, one per line. For example:

\`\`\`
Intake
Spec
Implement
Review
Done
\`\`\`

They are your blueprint of the process, to be read: **they do not run**. The steps that do run are defined in the **Agents → Pipelines** view.

## How to configure it (step by step)

1. Go to the **Agents** tab and add your process's roles. Pick each one's **role** and **model**, and write its **prompt**.
2. In the **Agents → Pipelines** view build the steps (plan, write, review, update a context folder) and say which role does each.
3. In **Settings → Agent consoles** write the workspace's instructions and register its context folders: consoles and background tasks both get them.
4. If you like, note your flow's phases in **Stages**, **one per line**.

## Best practices (brief)

- **Clear specs:** goal, scope (and out-of-scope), acceptance criteria, invariants.
- **A different role reviews:** whoever implements doesn't self-approve.
- **When in doubt, ask:** don't assume ambiguous requirements.
- **Model to match the role:** high reasoning → capable model; mechanical → light model.
- **One source of truth** for each task's status, moved as soon as reality changes.

## What runs and what does not

- **Agents with a role and a prompt: they run.** They carry out the steps of the pipelines on the Agents board.
- **Stages: they do not.** They are reference text.
- Pull-request reviews, the chat and "Fix with AI" do **not** use these agents: they have settings of their own.
`;
