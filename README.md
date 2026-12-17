# stformat

> [!NOTE]
> This project is AI generated but reviewed and maintained by a human.

An opiniated formatter for IEC 61131-3 Structured Text (ST) and TwinCAT XML project files.

There is nothing to configure. These are the choices it makes for you:

| Style            | Choice                                                                                    |
| ---------------- | ----------------------------------------------------------------------------------------- |
| Keywords         | Uppercase; identifiers keep their case                                                    |
| Indentation      | One tab per block level                                                                   |
| Line length      | 120 columns; a tab counts as four, a trailing comment does not count                      |
| Wrapping         | One list item or operand per line, operators leading; `THEN`/`DO` on its own line         |
| Your line breaks | Kept in bracketed lists and around operators, removed elsewhere in a statement            |
| Enums            | Always one value per line                                                                 |
| Blank lines      | At most one in a row; one is added after a closed block and between case labels           |
| Alignment        | None: one space around `:`, `:=` and binary operators                                     |
| Comments         | A space after the opener (`//note` becomes `// note`); the text itself is left alone      |
| Line endings     | Kept as in the input; a mixed file gets the one it uses most                              |

Only whitespace, keyword case and comment spacing ever change. The output is checked against the input before it is used; a file that fails that check, or has unclosed blocks or brackets, is reported and left untouched.

## Directives

Three comment directives switch formatting off. Ignored sections do not nest: the first `on` after an `off` ends the section. The name is matched case insensitively and may be written `stformat:off` or `stformat : off`.

| Directive            | Effect                                                          |
| -------------------- | --------------------------------------------------------------- |
| `// stformat:ignore` | Leave the whole file untouched (top of file only, see below)    |
| `// stformat:off`    | Copy everything up to `// stformat:on` verbatim                 |
| `// stformat:on`     | Resume formatting after an `off` directive                      |

`stformat:ignore` applies to the whole file, so it only counts in the comment block at the top of the file, above the first declaration. Further down it is an ordinary comment and formats nothing. A directive may stand on its own line or trail code on a line. Text inside an ignored region is copied byte for byte: it is not re-indented or wrapped, and a string literal spanning several lines keeps its content untouched. Directives are never rewritten themselves, so their spelling and case survive formatting.

```st
// stformat:ignore          <- top of file: nothing below is formatted
PROGRAM Untouched
    x:=1;
END_PROGRAM
```

```st
// stformat:off
VAR
	ugly    :   INT;   // copied verbatim, not re-aligned
END_VAR
// stformat:on
```

### From a stream

`stformat --stdin < file.st` honours the directives like a file does. For code that embeds the formatter, `formatter.Copy(dst, src)` formats any `io.Reader` into any `io.Writer`:

```go
n, err := formatter.Copy(os.Stdout, os.Stdin)
```

A file-level `stformat:ignore` is streamed straight through without being parsed, so an ignored stream can be of any size. Every other input is read in full first, because wrapping a line at 120 characters needs the whole line and the block structure around it.

When embedding, `formatter.FormatWith(source, ending)` imposes the line ending instead of detecting it. `XMLHandler` uses it so that the line breaks it inserts around a CDATA section follow the rest of the file, which a single-line section has no ending of its own to copy.

Supported formats:

- Plain ST: `.st`, `.iecst`, `.tcst`
- TwinCAT XML: `.tcpou`, `.tcgvl`, `.tcdut`, `.tcio` (formats the ST inside the CDATA sections of `<Declaration>` and `<ST>` elements; a section that does not look like ST is left alone)

## Install

### Package managers

| Package manager     | Command                                                        |
| ------------------- | -------------------------------------------------------------- |
| Go (source)         | `go install github.com/ysmilda/stformat@latest`                |
| Release binary      | archives + checksums on the [releases] page                    |

### Visual Studio and TwinCAT XAE

Each release carries two builds of the extension:

| File                             | For                                                          |
| -------------------------------- | ------------------------------------------------------------ |
| `stformat-<version>.vsix`        | Visual Studio 2022 and later, 64-bit XAE Shell (TwinCAT 4026) |
| `stformat-<version>-vs2017.vsix` | Visual Studio 2017/2019, 32-bit XAE Shell (TwinCAT 4024)      |

Open the `.vsix` to install it into Visual Studio. The VSIX installer does not
recognise the XAE Shell, so extract the matching file into the shell's
extensions folder from an elevated PowerShell and restart the shell:

```powershell
$shell = 'C:\Program Files (x86)\Beckhoff\TcXaeShell'   # 4024; 'C:\Program Files\Beckhoff\TcXaeShell' for 4026
$vsix  = 'stformat-<version>-vs2017.vsix'               # stformat-<version>.vsix for 4026
$ext   = "$shell\Common7\IDE\Extensions"
Add-Type -AssemblyName System.IO.Compression.FileSystem
if (Test-Path "$ext\StFormat") { Remove-Item "$ext\StFormat" -Recurse -Force }
[IO.Compression.ZipFile]::ExtractToDirectory((Resolve-Path $vsix), "$ext\StFormat")
(Get-Item "$ext\extensions.configurationchanged").LastWriteTime = Get-Date
```

The extension adds:

- **Format Structured Text** (Tools menu and the code editor's context menu):
  formats the active document.
- **Format Solution** (Tools menu and the solution's context menu in Solution
  Explorer): formats every supported file of the solution on disk, including
  all files of the TwinCAT PLC projects. For a TwinCAT solution it asks first,
  saves everything, closes the solution while the files are formatted and
  opens it again, because TwinCAT holds the PLC project in memory.
- Format on save, which can be turned off under **Tools > Options > StFormat**.

TwinCAT POUs, GVLs, DUTs and interfaces are formatted through the TwinCAT
automation interface, so the open editor is updated in place without a
"modified outside the editor" prompt. Other files are formatted in their text
editor buffer.

Undo (Ctrl+Z) reverts formatting in one step in Visual Studio text editors,
such as plain `.st` files. It does **not** undo formatting in TwinCAT editors:
TwinCAT does not record changes made through its automation interface in its
undo history, and undoing there can leave the editor showing text that no
longer matches the object. Format Solution cannot be undone either. Use source
control to revert formatting.

The extension keeps one `stformat --serve` process running per Visual Studio
window from the moment an ST document is opened, so a save does not have to
start a process. When it is not available, stformat is started for each save
instead.

Problems are logged to `%LOCALAPPDATA%\StFormat\stformat.log`, with the time
each stage of formatting a document took.

## Usage

```bash
stformat .                  # format files in place
stformat --check .          # exit 1 if any file needs formatting
stformat --diff file.st     # show what would change as a unified diff, without writing
stformat --stdin < file.st  # read ST from stdin
```

| Flag            | Default | Description                                  |
| --------------- | ------- | -------------------------------------------- |
| `--check`       | `false` | List every file that is not formatted and exit 1; combine with `--diff` to see the changes |
| `--diff`        | `false` | Print a unified diff for unformatted files instead of writing them; `git apply` and `patch -p1` read it |
| `--exclude`     |         | Skip files and directories whose name matches this pattern while walking a directory; repeatable (`--exclude '*_old.st' --exclude Generated`) |
| `-w`, `--write` | `true`  | Write formatted output back to the files; `--write=false` prints every file instead |
| `--stdin`       | `false` | Read ST from stdin and write the result to stdout |
| `--serve`       | `false` | Format ST sources from stdin until it ends, for editors; the protocol is described in `serve.go` |
| `--stdout`      | `false` | Print every file, formatted or not, instead of writing it |
| `-q`, `--quiet` | `false` | Suppress informational output                |
| `-v`, `--version` | `false` | Print version, commit and build date       |

Flags follow the GNU convention: long flags take two dashes (`--check`), and the one-letter forms one (`-q`). `stformat completion <shell>` prints a shell completion script.

All files are formatted before any is written: if one file cannot be formatted (for example malformed XML, or an `IF` without `END_IF`), nothing is written and the error names the file and line.

When walking a directory, hidden entries (`.git`, ...) and generated directories (`_Boot`, `_CompileInfo`, `_Deployment`, `_Libraries`, `bin`, `obj`) are skipped. A path named on the command line is always formatted.

| Exit code | Meaning |
| --------- | ------- |
| `0`       | Success; with `--check`, every file is formatted |
| `1`       | `--check` found files that need formatting |
| `2`       | An error: a file could not be read, parsed or formatted, or a flag was wrong |
