# grasp

A stdio [Model Context Protocol](https://modelcontextprotocol.io) server that
reproduces lemma's durable memory model: fragments with confidence that evolves
through use, relations between fragments, guides with practice records, and a
token-budgeted prompt injection block.

Built with the official Go SDK (`github.com/modelcontextprotocol/go-sdk`).

## Usage

```sh
go build -o grasp .
./grasp -cwd /path/to/project
```

The server speaks MCP over stdin/stdout using newline-delimited JSON-RPC.
Logs go to stderr.

Flags:

- `-cwd DIR` project directory, project memory is stored in
  `<cwd>/.grasp/memory.json` (default `.`)
- `-global FILE` global memory file (default
  `$XDG_DATA_HOME/grasp/memory.json`)
- `-project FILE` project memory file (override `-cwd`'s default location)
- `-decay linear|ebbinghaus` how unaccessed fragments age (default `linear`)

Example MCP client configuration:

```json
{
  "mcpServers": {
    "grasp": {
      "command": "/path/to/grasp",
      "args": ["-cwd", "/path/to/project"]
    }
  }
}
```

## Tools

| Tool | Purpose |
|---|---|
| `memory_save` | store a durable fact, pattern, lesson, warning, context or guide |
| `memory_search` | search project and global memory (empty query lists by value) |
| `memory_read` | read one fragment and its relations |
| `memory_delete` | delete an obsolete fragment |
| `memory_link` | relate two fragments (`supports`, `contradicts`, `supersedes`, `related_to`) |
| `memory_practice` | record that a guide was used and whether it worked |
| `memory_feedback` | record that a fragment was right or wrong |
| `memory_inject` | render the system-prompt memory block within token budgets |

Reading a fragment raises its confidence; negative feedback lowers it;
inactivity decays it lazily at read time. Data lives in diffable JSON files,
one global and one per project.
