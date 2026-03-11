# entireio-local

[日本語版 README はこちら](README.ja.md)

A local viewer for browsing [entire.io](https://entire.io) session history.

> **Note:** This is an unofficial tool created by an individual unaffiliated with entire.io. It is not an official entire.io product.

## Screenshot

![entireio-local viewer](docs/screen1.png)

## Overview

The online version of entire.io requires GitHub integration, but if you only need to review AI session history, you can read it directly from Git repository data. This tool reads entire.io checkpoint data from a local Git repository and lets you browse it in your browser.

## Features

- Browse branches and commits
- View AI session metadata (token usage, changed files, etc.)
- Read transcripts (conversation history)
- View commit diffs (unified diff)
- Multi-format support (Claude Code JSONL, OpenCode JSON, Gemini JSON)
- Safe read-only access via bare clone (does not affect working tree)

## Tech Stack

- **Backend:** Go (no external dependencies)
- **Frontend:** HTML / CSS / Vanilla JS (no frameworks)
- Reads repository data via Git CLI

## Usage

```bash
cd viewer
go run .
```

Open `http://localhost:8080` in your browser.

## License

MIT
