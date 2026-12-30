<div align="center">

<img src="assets/FreeFolio-logo.png" width="160" alt="FreeFolio logo">

# FreeFolio

**Organize files, write notes, use whiteboards, and connect AI in one local workspace.**

[简体中文](README.md) · English

[Download FreeFolio](https://github.com/OUBIGFA/FreeFolio/releases/latest) · [MIT License](LICENSE)

</div>

---

## Preview

| Drop a folder to create a space | Read and organize notes in one window |
| --- | --- |
| [<img src="assets/FreeFolio-space-create.en.png" width="100%" alt="A folder dropped on the space bar plus button to create a Weekend Trip space">](assets/FreeFolio-space-create.en.png) | [<img src="assets/FreeFolio-home.en.png" width="100%" alt="FreeFolio note editor, favorite documents, and space folders">](assets/FreeFolio-home.en.png) |
| Drop a folder onto **+**. Its files stay in place. | Switch between notes, lists, and folders. |

| Connect prompts and image generation on a whiteboard | Organize reading and travel notes in a table |
| --- | --- |
| [<img src="assets/FreeFolio-whiteboard.en.png" width="100%" alt="A sticky note, prompt node, and image generation node connected on a FreeFolio whiteboard">](assets/FreeFolio-whiteboard.en.png) | [<img src="assets/FreeFolio-database.en.png" width="100%" alt="Reading and travel records in a FreeFolio database table">](assets/FreeFolio-database.en.png) |
| Connect ideas to AI nodes as you build on a whiteboard. | View records by their status, tags, and properties. |

| Annotate a PDF | Browse documents outside your spaces |
| --- | --- |
| [<img src="assets/FreeFolio-pdf-review.en.png" width="100%" alt="Highlight and text annotation tools in the FreeFolio PDF reader">](assets/FreeFolio-pdf-review.en.png) | [<img src="assets/FreeFolio-filemode.en.png" width="100%" alt="A document and its outline in a FreeFolio file browsing tab">](assets/FreeFolio-filemode.en.png) |
| Highlight text and add comments. | Open document tabs and use the outline to navigate. |

| Write and format notes | Choose how FreeFolio looks |
| --- | --- |
| [<img src="assets/FreeFolio-writing.en.png" width="100%" alt="A FreeFolio note with headings, lists, a table, and a code block">](assets/FreeFolio-writing.en.png) | [<img src="assets/FreeFolio-settings.en.png" width="100%" alt="The FreeFolio appearance preview, theme, language, and sidebar settings">](assets/FreeFolio-settings.en.png) |
| Write with headings, lists, tables, and code. | Preview themes, languages, fonts, and sidebar positions. |

## About FreeFolio

FreeFolio is a local-first desktop workspace for files, notes, whiteboards, and AI assistance. Keep your materials on your computer and read or write offline.

## What you can do

### Drag a folder onto **+** to create a space

Start with an existing folder. FreeFolio adds it as a space without moving its files.

1. Find **+** in the space bar at the bottom of FreeFolio.
2. Drag a folder from your computer onto **+**.
3. FreeFolio creates a space named after the folder and shows its files.

Drop the same folder again to switch to its existing space.

### Organize notes, tasks, and reference files

- Write notes and plain-text files. Add images, tables, task lists, math formulas, and diagrams.
- Add properties such as status, date, and tags. Organize records in database tables, boards, calendars, and timelines.
- Search notes and PDF content. Find information with favorites, pins, outlines, and bookmarks.
- Export to PDF, Word, HTML, and long images, or back up a space.

### Open office files and PDFs

- Read Word, Excel, PowerPoint, WPS, OpenDocument, RTF, and OFD files. Office files open as read-only documents.
- To edit office file content, save an editable Markdown copy.
- Search a PDF and view its thumbnails and contents. Highlight, underline, mark, draw, or add text, then save your annotations to the PDF.
- Rotate, move, and remove PDF pages. Split, merge, and extract pages, or add and remove a password.
- Browse e-books, emails, mind maps, diagrams, and archives in read-only mode.

### Use whiteboards and AI

- Add sticky notes, pictures, and shapes to a whiteboard. Connect them to organize ideas.
- Add AI text, image, and video nodes. Select an available model or service to generate images, edit pictures, or make videos.
- Ask OneBot about notes and PDFs in the current space, with references to the source passages.
- Compare a note with a whiteboard in split view, or read multiple documents side by side.

### Create and inspect 3D models

- Connect prompts, pictures, and existing models on a whiteboard to generate 3D models with available services such as TRELLIS.2, Pixal3D, and Hunyuan.
- Import GLB, OBJ, and STL files. Rotate a model and inspect it on a whiteboard.
- Use quad remeshing to create a new OBJ while keeping the input model unchanged.
- Three.js, Sculta, and some local models are optional. Check their download and hardware requirements in **Settings → Optional resources**.

## Download and start

### Install

1. Open the [latest FreeFolio download page](https://github.com/OUBIGFA/FreeFolio/releases/latest).
2. On Windows x64, download the installer that ends in **-Setup.exe**.
3. Open the installer and follow the instructions on the screen.

### Get started

1. **Add a folder:** Drag a folder onto **+** in the space bar at the bottom of FreeFolio.
2. **Create a note:** Select **+** above the file list.
3. **Open a note in your space:** Select the note in the file list.
4. **Open a document outside your space:** Select **Open File** to use a file browsing tab.
5. **Return to your workspace:** Select **Return to workspace**. Press **Ctrl+Shift+B** to reopen your file browsing tabs.

FreeFolio saves notes automatically by default. If you turn off **Settings → Writing → Autosave**, save your changes manually.

## Options

- **Connect an AI service:** Add a service or sign in to ChatGPT in **Settings → OneBot**. Cloud AI needs an internet connection and may cost money. Some local models and whiteboard tools require separate downloads.
- **Sync a space:** Connect a service in **Settings → GitHub Sync** or **Settings → Cloud Sync**, then select the space. Sync is off by default and does not start when enabled.
- **Change the appearance:** Set the theme, font, font size, line spacing, page width, and sidebar position in **Settings → Appearance** and **Settings → Writing**.
- **Install whiteboard fonts:** Download and install fonts in **Settings → Appearance → Whiteboard fonts**. Installed fonts are also available to other apps for your system user.
- **Transcribe audio:** Open **Common actions → Audio transcription** and select a downloaded local model or OneBot online model. Online transcription sends audio to the service and may cost money.
- **Back up a space:** Open **Common actions → Workspace backup and restore**. Restore creates a new folder and does not replace the original space.

## Notes

- You do not need an internet connection to read, write, or use a whiteboard. Cloud AI, sync, update checks, and resource downloads need an internet connection.
- Office files open in read-only mode. Changes you make to an editable Markdown copy do not change the original office file.
- Connect a sync service and select a space before syncing. Check which space you selected before enabling sync.
- The installer does not include whiteboard fonts or some models. Download these from the optional resources page when you need them.
- Some 3D models need compatible ComfyUI and hardware. Quad remeshing saves a new OBJ and keeps the input model unchanged.
- Online AI and cloud generation may cost money. Review your service's pricing before you send a request.
- Space backups include saved files from the selected space. They exclude app settings and attachments stored outside that space.

## Sources and license

FreeFolio builds on [ArcMD](https://github.com/Ciao1019/ArcMD) and uses the MIT License. See [third-party credits](third_party/README.md).

[MIT License](LICENSE)
