# The Midden App

The App is a web page that runs on your computer. You use it to browse the
AI sessions recorded on your computer, collect evidence from them, and work
with an assistant that writes findings, articles, presentations and
long-form pieces into your files.

`midden-ui` serves the page on 127.0.0.1. It uses Core (`midden`) to read
your sessions, and runs `compa-kernel` 0.0.3, the agent runtime of
[Compa](https://github.com/kayiik/compa), as the assistant. Both come with
the App; see [Installing](install.md).

## Start and stop

- **Windows:** choose Midden in the Start menu. A console window opens and
  your browser opens Midden.
- **macOS:** open Midden in `~/Applications`. **Linux:** choose Midden in
  your application menu. Midden runs without a window.
- **Anywhere:** run `midden-ui` in a terminal.

To stop Midden, choose **Quit Midden** at the top of the page. A running turn
is stopped first. On Windows you can also close the console window, and in a
terminal press Ctrl+C.

At start the App prints its address and opens it in your browser:

```
Midden App <version>: http://127.0.0.1:18890/?key=...
Your files: ...
Powered by Compa 0.0.3
```

The key changes at every start, so an old bookmark shows "Open Midden from
its Start entry"; start Midden again instead. Starting Midden while it runs
opens the running App. Closing the browser doesn't stop it.

### Options

```
Usage of midden-ui:
  -core string
        Midden core executable (defaults to the sibling binary)
  -data string
        the App's data folder (defaults to the per-user Midden folder)
  -kernel string
        compa-kernel executable (defaults to app/compa-kernel beside midden-ui)
  -listen string
        loopback listen address (default "127.0.0.1:18890")
  -no-open
        do not open the browser automatically
  -skills string
        skills folder (defaults to the sibling skills folder)
  -version
        print the release version without opening data
```

`--listen` accepts only a loopback IP address. If port 18890 is taken, the
App stops with an error: use another port, such as
`--listen 127.0.0.1:18891`, or `127.0.0.1:0` for any free port.

## Screens

Sessions, Sources and Files work without a model. The assistant needs one;
see [Models](#models).

The App opens in **Assistant**. Start typing without choosing a collection
or output. With no model, you can still draft a question, browse sessions
offline, inspect sources or use the local tools in Create.

### Create

Start by asking about your past agent sessions, or browse Sessions without
a model. Neither requires a collection or a decision about what to make.
If you already know the outcome you want, choose
article, short form, report/digest, teaching, slides, lessons/skill proposal,
replay, narrated video, illustration/diagram, long-form or investigation.
Preparation creates a fresh conversation with the selected evidence and an
editable request; review it before sending. Each conversation keeps its own
draft and pending source context. Replay export uses Core directly without
a chat model and retains its timing/source metadata.

Create does not choose a topic, collection or format for you. A deep-linked
collection or an explicit selection is not replaced. If that collection
goes missing, choose a new scope before continuing. Model-assisted actions explain when a model is required,
while replay and local bundles remain available offline.

### Project

Filter recorded sessions by repository and follow explicit source IDs into
collections and `midden.deliverables/v1` manifests. Only existing declared
outputs appear; unrelated/unassociated files remain in Files. Bounded
snapshots and unchecked collection/receipt integrity are stated separately.
An empty deliverables section links directly to Files.

### Usage

Recorded call-time summaries by project, UTC Monday week, model and harness.
Unknown costs remain unknown, recorded zero remains zero, and AIU is separate
from USD. Undated calls remain undated. These summaries are not hours worked.

### Capabilities and voice

See the operations stored service catalogs actually declare, including chat,
transcription, speech, images and video. Connection readiness and declarations
are not proof of successful generation. Audio/image chat input is not inferred
to be an independent transcription, speech or image-generation endpoint.

Select a ready transcription model, record/upload audio and review the text
before appending it to your request. Microphone access is a browser choice;
leaving the view stops recording. Speech synthesis sends the selected text
to the selected declared service and supplies a player/download. Listen to
check the result. Missing device/service capability stays actionable.

### Scheduled jobs

Create/edit recurring digest/report requests, choose an existing conversation
for delivery, enable/disable/remove jobs and queue a one-time run. Schedules
are stored through the same pinned Compa scheduler SDK and lock as the kernel;
the App does not start another scheduler. Runs use the currently configured
assistant/model and can create files and send later replies into that conversation.

The kernel notices external store changes within one minute. Scheduling runs
while the App/kernel runs; stopping the App stops it. Cron slots missed while
stopped are not replayed; recent one-time jobs may run after restart. Review
actual run/error state and delivered artifacts rather than treating a saved
schedule as successful generation. Every repeat is at least one minute.

### Sessions

Your sessions from Copilot CLI, Claude Code, OpenCode and Codex CLI, newest
first. Filter by tool, age and workspace, and choose whether to include
automated sessions. **Find text across sessions** searches all four stores,
including OpenCode's visible text parts, with bounded deterministic ranking.

The Tool filter is built from the Core's active harness profiles and the
stores currently read, so custom declarative harnesses appear without
inventing providers or replacing an existing selection. **Sources read**
lists the stores checked. Read errors and warnings remain visible even
when no sessions are returned.

Session titles are ordinary links to their evidence routes, and table rows
retain mouse selection without adding extra row Tab stops.

A session shows its workspace, times, size, recorded model usage and a brief:
its goal, its recent turns and its last answer. From there you can open its
evidence, copy the command that resumes it in its own agent, or ask the
assistant about it.

### Evidence

A pinned view of one session, 24 records per page. Search within it, show
the records around one, and refresh it when the session has newer activity.
Tick records to build a selection, then:

- **Collect into workspace** saves them as a new collection in your files,
  optionally with the images and files they reference. You can omit local
  workspace paths from the manifest. This does not redact the records or
  attachments, and omitting paths can limit workspace associations.
- **Use in chat** hands them to the assistant.

### Sources

The collections in your files: folders with `manifest.json`, `records.jsonl`
and `assets/`, as made by Collect. Each shows its records, source sessions,
assets and integrity. You can read, search and verify a collection, export it
as a folder, JSON Lines or Markdown, merge collections into a new one, or
start any of the shared creation/learning workflows from it.

Each collection keeps the four primary starters visible: Investigation,
Article, Presentation and Long-form. The remaining outcomes stay in a
**More outcomes** drawer that remembers whether it was open. Replay,
Context pack, Skill bundle, Flow bundle and Corpus export open the matching
Create route with the collection preselected; model-assisted choices keep
their normal assistant workflow.

### Files

Everything in your files folder. Markdown files preview formatted, and **Show
source** shows their text; other text files preview as plain text. HTML files
preview in an isolated frame that runs their scripts but blocks the network.
Images/diagrams, local audio/video and browser-supported PDF documents have
native previews/players; other files can be downloaded. **Ask for a revision**
hands a file to the assistant. **Revisions, receipts and sharing review**
retains editable snapshots, optionally binds them to a selected evidence pack,
compares source files side by side and runs the current receipt/sharing checks.
Results become outdated when files or check inputs change.

**Check a quote against a source record** confirms that quoted words appear
in a record of a collection. It checks the text, not whether the quote is
true. **Find matching records** normalizes a Markdown quote and searches the
selected collection, then lets you fill the Record field with one result.

**Filter files** searches the flat workspace file list without losing the
selected filter when the file list refreshes or selection changes.

### Assistant

Conversations with the assistant. Give it context with **Use in chat** on a
session, evidence, a collection or a file; **Preview what's sent** shows
the references that will accompany your words. Attaching them does not send
a turn. Pending selections stay with that draft across a reload in the same
tab. Send with Ctrl+Enter (Cmd+Enter on
macOS).

Your messages show as you typed them; attached references are shown separately.
Existing saved messages keep their original wording. The assistant's replies are formatted:
headings, lists, tables, code and links, which open in a new tab. A turn that
fails, is stopped or is interrupted says so after the reply.
For a failed turn, **Restore draft** puts its question and selected context
back in an empty composer. It never overwrites another draft, sends the
request or undoes work. Inspect saved files first. **Change model** opens
Models without resending anything to a different provider.

Messages and files the assistant sends during a turn show in its reply. A
reply it gives later on its own, such as a reminder it scheduled or a
background task's report, appears in its conversation while Midden runs. It
posts only into the conversation it was asked in, unless you set
`tools.message.targets` in `kernel/config.json` to `any`.

A confirmed source read can open its exact record from the turn. Larger sets
are folded under **Records read**. An exact ID in text, brackets or inline
code can reopen an unambiguous source from this or an earlier turn. A
record read from a portable collection opens from that verified collection
without requiring the original session or a local view cache.

Edits and appends confirmed by the assistant's file tools have their own
file links. Chat can also open replay files and their metadata, video plans, context
packs and the manifests of exported skills, flows and corpora. A file link
checks the version Midden observed before opening it. If it has
changed, choose its current version separately in Files. A path in the
assistant's prose or a tool's elapsed time alone does not create a result link.

One turn runs at a time across the App. **Stop** cancels the turn; files it
already wrote stay. **Tool activity** lists the tools the assistant used in
the turn and any approval it is waiting for.

When the assistant needs your decision, such as the audience or the length
of an article, it can ask you. Its questions show as a card in the
conversation, each with its options, the one it suggests marked
Recommended. Choose an option, write your own answer, or both, and choose
**Send answer**; or **Cancel question**. The turn waits for your answer for
up to 30 minutes, and its reply keeps what it asked and what you answered.

**Delete conversation** removes the open conversation after you confirm:
its messages in the App and the assistant's own record of it. Files it made
stay in your files, and so do notes the assistant kept in its memory. A
conversation can't be deleted while its turn runs.

The app does not automatically add its chat history to searchable source
sessions. To carry a decision into another conversation or compatible host,
keep the original evidence and an explicitly saved note or edited draft.
A note interpreting a session is not an independent confirmation of it.

### Models

The assistant needs a model you connect here:

- **Try free models** connects the keyless services that answer: Kilo Code,
  LLM7.io, OVH AI Endpoints and Pollinations.ai. The first one that answers
  becomes the default if you have none. The page tests tool calling on
  that new default and offers **Return to chat** on success. The checks
  do not send your draft or session text. When you send a message, the
  selected public service can receive the conversation and evidence the
  assistant reads. A short test cannot guarantee capacity for a full turn.
  For an unchecked free default, choose **Check model for chat**. If a
  check fails, use **Check again** later or test another model under
  **Connected**. The page never switches an existing default for you.
- **Find local model servers** looks on this computer for Ollama (port 11434),
  LM Studio (1234), llama.cpp or LocalAI (8080), vLLM (8000) and Jan (1337).
- **With an API key or address** connects a provider from Compa's list, such
  as OpenAI, Anthropic, Google Gemini, Mistral AI, Groq, OpenRouter or Azure
  OpenAI, or any OpenAI-compatible or Anthropic-compatible address. The App
  lists the provider's models with your key and makes the first one the
  default if you have none.
- **From an extension service** connects the providers of a separate service
  you run, including providers you sign in to. Midden connects declared chat
  and creation/media operations; only chat models enter the chat picker, and
  media declarations appear in Capabilities. Whenever the
  service is connected, Models shows its providers as the service declares
  them, with what each needs: nothing, a token you paste, or a sign-in. If
  the service doesn't answer, it shows the providers as Midden last saw them,
  and why.
- **Test tool calling** checks that a model returns a tool call, which the
  skills need. It sends one request with a harmless tool and reads no files.
  The request is shaped as the assistant's are: streamed, with the same
  limits and settings. When it fails, it says why, in the provider's words
  where it gave any; a provider that refuses the request refuses the
  assistant's turns the same way.
- **Routes** list several models in order: if one is busy or fails, the next
  one answers. A route can be the default.

The provider cards can be searched or filtered to All, Local or Custom
without replacing open model details or an unsaved default selection.

Model settings can't change while a turn runs.

## The assistant

- It is Compa's agent, named Midden. For each request it reads the skill
  that fits and follows it: investigation, article, presentation or
  long-form and the other shared creation/learning/media workflows. See [the skills](skills.md).
- Its model must support tool calling. If the model refuses tools, the turn
  fails with a message saying so instead of answering without them; in a
  route, the next model takes the turn.
- It runs `midden` and has Pandoc 3.12, so it can make HTML slides, HTML
  books and EPUB. The App includes no browser or Python, so PDF and the
  screenshot check depend on what your computer has.
- Your files are the `files` folder of its workspace. It is told to run its
  commands and save its work there. Its commands run in Windows PowerShell
  on Windows and in `sh` elsewhere.
- Its file tools reach only its workspace and the skills. Its commands run
  with your account; this is not a sandbox. It can also search and fetch web
  pages.

### Approvals

The App uses Compa's default approval policy. The assistant reads and writes
files in its workspace, runs commands, and searches and fetches web pages
without asking. It asks before installing a skill, and before an added
module tool that may cost money, reach the network or change things outside
your computer. A request you don't answer within 60 seconds is refused.

To be asked before every command, add an approval rule to `kernel/config.json`
in the App's data folder, alongside the settings already there, and restart
Midden:

```json
"tools": { "approval": { "rules": [ { "tool": "exec", "action": "ask" } ] } }
```

The App keeps such rules when it writes its own settings.

## Where the App keeps its data

| System | Folder |
|---|---|
| Windows | `%LOCALAPPDATA%\Midden` |
| macOS | `~/Library/Application Support/Midden` |
| Linux | `~/.local/share/midden`, or `$XDG_DATA_HOME/midden` |

`--data` uses another folder. Inside it:

| Path | What it holds |
|---|---|
| `workspace/files/` | Your files: everything the assistant makes for you, and your collections. |
| `workspace/` | The assistant's own folder: `AGENT.md` (rewritten at each start), its history, memory and state. |
| `kernel/` | Compa's settings: `config.json`, `auth.json` (API keys and sign-ins, as plain JSON), `model_catalogs.json`, and its logs in `logs/`. |
| `app/` | The App's state: `sessions.json` (your conversations), `model-checks.json`, and `kernel.log`. |
| `midden-ui.lock` | Lets one App run per data folder. |

Core keeps its own state in `~/.midden`, shared with the `midden` command.
Uninstalling Midden keeps all of this.

The first start after an upgrade from 0.3 moves the 0.3 App's files into
`workspace/files` and copies its model connections. The old `host-state`
folder is left as it was.

## Privacy and security

- The page and everything behind it listen only on 127.0.0.1. The App
  answers only a browser that opened the address with this launch's key,
  and every change needs a token from the same launch.
- What you send in a conversation, with the context you add, goes to the
  model provider of your default model or route. The Models screen contacts
  providers when you list models, test them or try free models. The
  assistant's web tools contact the sites it searches and fetches.
- API keys stay in `kernel/auth.json` and are never shown in the page again.
- Midden and Compa send no telemetry.

## Troubleshooting

- **"The assistant is not running"** comes with the reason. When the
  assistant stops unexpectedly the App restarts it, unless it stopped three
  times within five minutes; saving a model setting also restarts it. Its
  output is in `app/kernel.log` (latest run only) and Compa's log in
  `kernel/logs/gateway.log`. Restart Midden to try again.
- **Port in use:** start with `--listen 127.0.0.1:18891`, or another free
  port.
- **"This Midden page is from an earlier launch":** start Midden again from
  its Start entry or with `midden-ui`.
- **"Midden is already running for this data folder, but it does not
  answer":** stop the other `midden-ui` and start again.
- **A file the assistant made isn't in Files:** it saved it outside
  `workspace/files`; ask it to save there.
- **"conversation history limit reached"** or **"Midden keeps at most 200
  conversations":** the App keeps up to 200 conversations, at most 8 MiB in
  `app/sessions.json`. Delete conversations you no longer need.
