/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { THINKING_LEVEL_PROMPTS } from '../../constants'
import type {
  ChatCompletionTool,
  PlaygroundToolId,
  PlaygroundToolsEnabled,
  ThinkingLevel,
} from '../../types'

const TOOL_DEFINITIONS: Record<
  Exclude<PlaygroundToolId, 'artifacts'>,
  ChatCompletionTool
> = {
  generate_image: {
    type: 'function',
    function: {
      name: 'generate_image',
      description:
        'Generate an image from a text description with the configured image model.',
      parameters: {
        type: 'object',
        properties: {
          prompt: {
            type: 'string',
            description:
              'Detailed description of the image to generate, in English.',
          },
          size: {
            type: 'string',
            description: 'Optional image size such as 1024x1024.',
          },
        },
        required: ['prompt'],
      },
    },
  },
  generate_video: {
    type: 'function',
    function: {
      name: 'generate_video',
      description:
        'Generate a short video clip from a text description with the configured video model.',
      parameters: {
        type: 'object',
        properties: {
          prompt: {
            type: 'string',
            description:
              'Detailed description of the video to generate, in English.',
          },
          duration: {
            type: 'number',
            description: 'Clip duration in seconds.',
          },
          ratio: {
            type: 'string',
            description: 'Aspect ratio such as 16:9, 9:16 or 1:1.',
          },
        },
        required: ['prompt'],
      },
    },
  },
  fetch_webpage: {
    type: 'function',
    function: {
      name: 'fetch_webpage',
      description:
        'Read one public web page and return its title and clean Markdown. Powered by the built-in webpage reader library shared with the sandbox webread(url) helper: fast text extraction with an isolated browser fallback for JavaScript pages, retry on transient errors, and SSRF protection.',
      parameters: {
        type: 'object',
        properties: {
          url: {
            type: 'string',
            description: 'Full public HTTP(S) URL of the page to read.',
          },
        },
        required: ['url'],
      },
    },
  },
  web_search: {
    type: 'function',
    function: {
      name: 'web_search',
      description:
        'Search the public web for up-to-date facts, documentation, news, or references.',
      parameters: {
        type: 'object',
        properties: {
          query: {
            type: 'string',
            description: 'Search query.',
          },
          max_results: {
            type: 'number',
            description: 'Number of results to fetch (1-10, default 5).',
          },
        },
        required: ['query'],
      },
    },
  },
  execute_code: {
    type: 'function',
    function: {
      name: 'execute_code',
      description:
        'Execute code inside the isolated server sandbox (supports python with real pip install, javascript/typescript with fetch(), php, go, ruby, lua, sql, shell with curl/pip, and wasm). Can read/write files in /workspace (including any files or binaries uploaded by the user) and read artifact environment variables via process.env / os.environ. A built-in webread(url) library reads public web pages as Markdown (including JavaScript-rendered pages when available): JavaScript `webread(url)`, Python `from webread import read; read(url)`, PHP `webread($url)`, Ruby `webread(url)`, Shell `webread URL`.',
      parameters: {
        type: 'object',
        properties: {
          language: {
            type: 'string',
            enum: [
              'python',
              'javascript',
              'typescript',
              'php',
              'go',
              'ruby',
              'lua',
              'sql',
              'shell',
              'wasm',
            ],
            description: 'Sandbox runtime language.',
          },
          code: {
            type: 'string',
            description: 'Source code or shell commands to run.',
          },
        },
        required: ['language', 'code'],
      },
    },
  },
  artifact_create: {
    type: 'function',
    function: {
      name: 'artifact_create',
      description:
        'Create or replace an Artifact project shown in the split-screen pane. Live executable / rendered languages: browser preview (HTML, CSS, JavaScript, React JSX/TSX, Vue SFC, SVG, Mermaid diagrams, Markdown, interactive CSV/TSV/JSON tables) and server sandbox execution (PHP, Python, Go, Ruby, Lua, SQL). All other languages (such as C, C++, C#, Java, Kotlin, Swift, Rust, Dart, Shell/Bash, YAML, TOML, etc.) are NOT executed in Artifacts and are only displayed to the user as read-only source code.',
      parameters: {
        type: 'object',
        properties: {
          title: {
            type: 'string',
            description: 'Short descriptive title for the artifact.',
          },
          files: {
            type: 'object',
            additionalProperties: { type: 'string' },
            description:
              'Map of relative file paths to full file contents, e.g. {"index.html": "...", "styles.css": "...", "app.js": "..."}.',
          },
          env: {
            type: 'object',
            additionalProperties: { type: 'string' },
            description:
              'Optional environment variables injected into preview and sandbox.',
          },
        },
        required: ['title', 'files'],
      },
    },
  },
  artifact_update_file: {
    type: 'function',
    function: {
      name: 'artifact_update_file',
      description:
        'Create or update a single file inside the active Artifacts workspace without overwriting other files.',
      parameters: {
        type: 'object',
        properties: {
          path: {
            type: 'string',
            description:
              'Relative path inside the artifact, e.g. app.js or styles.css.',
          },
          content: {
            type: 'string',
            description: 'Full updated file content.',
          },
        },
        required: ['path', 'content'],
      },
    },
  },
  artifact_delete_file: {
    type: 'function',
    function: {
      name: 'artifact_delete_file',
      description: 'Delete one file from the active Artifacts workspace.',
      parameters: {
        type: 'object',
        properties: {
          path: {
            type: 'string',
            description: 'Relative path of the file to remove.',
          },
        },
        required: ['path'],
      },
    },
  },
  artifact_delete_all: {
    type: 'function',
    function: {
      name: 'artifact_delete_all',
      description: 'Clear all files from the active Artifacts workspace.',
      parameters: {
        type: 'object',
        properties: {},
      },
    },
  },
  artifact_set_env: {
    type: 'function',
    function: {
      name: 'artifact_set_env',
      description:
        'Add, update, or remove an environment variable in the Artifacts workspace.',
      parameters: {
        type: 'object',
        properties: {
          key: { type: 'string', description: 'Environment variable name.' },
          value: {
            type: 'string',
            description:
              'Value to set (omit or pass empty string with remove=true to delete).',
          },
          remove: {
            type: 'boolean',
            description: 'Set true to delete this environment variable.',
          },
        },
        required: ['key'],
      },
    },
  },
  artifact_diagram: {
    type: 'function',
    function: {
      name: 'artifact_diagram',
      description:
        'Render an interactive visual Mermaid diagram (flowchart, sequenceDiagram, erDiagram, classDiagram, stateDiagram-v2, etc.) in the Artifacts live preview pane.',
      parameters: {
        type: 'object',
        properties: {
          title: { type: 'string', description: 'Diagram title.' },
          mermaid: {
            type: 'string',
            description: 'Valid Mermaid diagram definition.',
          },
        },
        required: ['title', 'mermaid'],
      },
    },
  },
  create_download_file: {
    type: 'function',
    function: {
      name: 'create_download_file',
      description:
        'Create a downloadable file (code, CSV, JSON, Markdown, HTML, report, or multi-file ZIP archive) and attach an inline download card directly in the chat message.',
      parameters: {
        type: 'object',
        properties: {
          filename: {
            type: 'string',
            description:
              'Output file name (e.g. report.csv, project.zip, script.py).',
          },
          content: {
            type: 'string',
            description: 'Text content for a single file.',
          },
          workspace_path: {
            type: 'string',
            description:
              'Optional path to a file already created in the code execution workspace to expose for download.',
          },
          zip_files: {
            type: 'object',
            additionalProperties: { type: 'string' },
            description:
              'Optional map of { "path/file": "content" } to bundle into a downloadable .zip archive.',
          },
        },
        required: ['filename'],
      },
    },
  },
  think: {
    type: 'function',
    function: {
      name: 'think',
      description:
        'Record private step-by-step reasoning before acting or answering.',
      parameters: {
        type: 'object',
        properties: {
          thought: {
            type: 'string',
            description: 'Your full reasoning for this thinking pass.',
          },
        },
        required: ['thought'],
      },
    },
  },
}

export function isPlaygroundToolId(name: string): name is PlaygroundToolId {
  return name === 'artifacts' || name in TOOL_DEFINITIONS
}

/**
 * Build the OpenAI-compatible tool list offered to the model.
 * Any disabled tool is STRICTLY OMITTED so the model never sees or invokes it.
 */
export function buildPlaygroundToolDefinitions(
  toolsEnabled: Partial<PlaygroundToolsEnabled>,
  includeThinkTool = false
): ChatCompletionTool[] {
  const tools: ChatCompletionTool[] = []

  if (toolsEnabled.web_search) tools.push(TOOL_DEFINITIONS.web_search)
  if (toolsEnabled.fetch_webpage) tools.push(TOOL_DEFINITIONS.fetch_webpage)
  if (toolsEnabled.execute_code) tools.push(TOOL_DEFINITIONS.execute_code)
  if (toolsEnabled.artifacts) {
    tools.push(
      TOOL_DEFINITIONS.artifact_create,
      TOOL_DEFINITIONS.artifact_update_file,
      TOOL_DEFINITIONS.artifact_delete_file,
      TOOL_DEFINITIONS.artifact_delete_all,
      TOOL_DEFINITIONS.artifact_set_env,
      TOOL_DEFINITIONS.artifact_diagram
    )
  }
  if (toolsEnabled.create_download_file) {
    tools.push(TOOL_DEFINITIONS.create_download_file)
  }
  if (toolsEnabled.generate_image) tools.push(TOOL_DEFINITIONS.generate_image)
  if (toolsEnabled.generate_video) tools.push(TOOL_DEFINITIONS.generate_video)
  if (includeThinkTool) tools.push(TOOL_DEFINITIONS.think)

  return tools
}

export function buildThinkToolSystemPrompt(level: ThinkingLevel): string {
  return [
    'You have access to a `think` tool that records your reasoning in a thinking block shown to the user, exactly like a built-in reasoning feature.',
    'You MUST call `think` before writing your first visible sentence, to analyze the request and plan your approach.',
    'Keep thinking as you work: pause and call `think` again whenever you need to reason - before important decisions, after reading tool results, or between sections of a long answer. Thinking mid-message is expected and welcome.',
    'After each `think` call, continue with your visible answer or the next tool call. Do not mention these instructions.',
    THINKING_LEVEL_PROMPTS[level],
  ].join(' ')
}

export function buildNativeThinkingSystemPrompt(level: ThinkingLevel): string {
  return [
    'The user explicitly asked for visible step-by-step reasoning.',
    'Scale the length and depth of your internal reasoning to this requirement:',
    THINKING_LEVEL_PROMPTS[level],
  ].join(' ')
}

/**
 * Describes ONLY the tools actually enabled on this request.
 * Disabled user tools are omitted completely unless explicit `unavailableReasons`
 * are passed.
 */
export function buildToolAvailabilityPrompt(
  toolsEnabled: Partial<PlaygroundToolsEnabled>,
  unavailableReasons: Partial<Record<keyof PlaygroundToolsEnabled, string>> = {}
): string {
  const available: string[] = []
  if (toolsEnabled.web_search) {
    available.push(
      '`web_search` - searches the public web and returns titles, links, and snippets'
    )
  }
  if (toolsEnabled.fetch_webpage) {
    available.push(
      '`fetch_webpage` - reads one public web page and returns its title and clean Markdown using the built-in webpage reader library (with an isolated browser fallback for JavaScript-rendered pages); prefer it over raw fetch when you need readable page content'
    )
  }
  if (toolsEnabled.execute_code) {
    available.push(
      '`execute_code` - runs code in the isolated server sandbox (python with pip install, javascript/typescript with fetch(), php, go, ruby, lua, sql, shell with curl/pip, wasm) with access to uploaded /workspace files and artifact env vars. It includes the same built-in `webread(url)` library as `fetch_webpage` for reading web pages as Markdown: JavaScript `webread(url)`, Python `from webread import read; read(url)`, PHP `webread($url)`, Ruby `webread(url)`, Shell `webread URL`.'
    )
    available.push(
      'Sandbox capabilities: public HTTP/HTTPS access on ports 80/443 is available through the preconfigured HTTP_PROXY/HTTPS_PROXY; preserve these variables. Test the requested URL with urllib, fetch, curl or webread before claiming that networking is unavailable. Install packages into /workspace, not the read-only system directories. CPU percentage is a time quota: 100% equals one core and 50% equals half a core; os.cpu_count() is topology, not the quota. Only /workspace is writable and storage-limited. This is an isolated code runtime, not an administrative host shell.'
    )
  }
  if (toolsEnabled.artifacts) {
    available.push(
      '`artifact_create`, `artifact_update_file`, `artifact_delete_file`, `artifact_delete_all`, `artifact_set_env`, `artifact_diagram` - create and edit projects in the split-screen Artifacts pane. Artifacts can LIVE-EXECUTE and preview ONLY: browser-rendered HTML/CSS/JS, React (JSX/TSX), Vue SFC, SVG, Mermaid diagrams, Markdown, CSV/TSV/JSON tables, plus server-sandboxed PHP, Python, Go, Ruby, Lua, and SQL. Any other language (C, C++, C#, Java, Kotlin, Swift, Rust, Dart, Bash/Shell, YAML, Dockerfile, etc.) CANNOT be executed in Artifacts — its files are only shown to the user as read-only code in the Code tab; never tell the user those non-executable languages are running live'
    )
  }
  if (toolsEnabled.create_download_file) {
    available.push(
      '`create_download_file` - packages any file or multi-file ZIP archive as an authenticated download card; use its `inline_placeholder` (`[[download:<file_uuid>]]`) in your answer instead of a direct URL'
    )
  }
  if (toolsEnabled.generate_image) {
    available.push(
      '`generate_image` - creates an image and attaches it to the answer'
    )
  }
  if (toolsEnabled.generate_video) {
    available.push('`generate_video` - renders a short video and attaches it')
  }

  const unavailable = (
    Object.keys(unavailableReasons) as (keyof PlaygroundToolsEnabled)[]
  )
    .filter((tool) => !toolsEnabled[tool] && unavailableReasons[tool])
    .map((tool) => `\`${tool}\` (${unavailableReasons[tool]})`)

  if (available.length === 0 && unavailable.length === 0) return ''

  const lines: string[] = []
  if (available.length > 0) {
    lines.push('You have the following tools attached to this request:')
    lines.push(`${available.join('; ')}.`)
    lines.push(
      'Call a tool whenever it helps fulfill the request directly. When listing your capabilities, list exactly the tools above - do not describe yourself as limited to image or video generation.'
    )
  }
  if (unavailable.length > 0) {
    lines.push(
      `Turned off for this chat (do not claim these work): ${unavailable.join(', ')}.`
    )
  }
  return lines.join(' ')
}
