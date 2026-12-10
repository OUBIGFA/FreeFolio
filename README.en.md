<div align="center">

<img src="assets/FreeFolio-logo.png" width="160" alt="FreeFolio logo">

# FreeFolio

**A local-first desktop multi-function workbench.**

[简体中文](README.md) · English

<a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-C912D6" alt="MIT License"></a>

</div>

---

## Preview

[![FreeFolio main workspace with the note editor on the left, OneBot assistant in the center, and space sidebar on the right](assets/FreeFolio-home.png)](assets/FreeFolio-home.png)

[![Whiteboard AI nodes: a text node feeds an image generation node, whose result becomes the reference image for the next node](assets/FreeFolio-whiteboard.png)](assets/FreeFolio-whiteboard.png)

<p align="center">
  <a href="assets/FreeFolio-filemode.png"><img src="assets/FreeFolio-filemode.png" width="48%" alt="File browsing mode with a document tab and floating outline on the right"></a>
  <a href="assets/FreeFolio-settings.png"><img src="assets/FreeFolio-settings.png" width="48%" alt="Settings page showing the live appearance preview, language, and sidebar position options"></a>
</p>

[Workspace](assets/FreeFolio-home.png) · [Whiteboard](assets/FreeFolio-whiteboard.png) · [File browsing](assets/FreeFolio-filemode.png) · [Settings](assets/FreeFolio-settings.png)

## About FreeFolio

FreeFolio is a local-first desktop multi-function workbench. It puts office file viewing, note writing, whiteboards, and an AI assistant in one window.

FreeFolio saves your notes, files, and whiteboards in folders on your computer. You can read, write, and draw without an internet connection.

## What you can do

### Office files and multiple formats

FreeFolio opens common office files and reference files in one window. You do not need to switch between many apps.

- **Open office files directly.** Open Word, Excel, PowerPoint, WPS, OpenDocument, RTF, and OFD files. FreeFolio opens these files in read-only mode and does not change the original file. Select **Save as an Editable Markdown Copy** to create an editable note.
- **Read and edit PDF pages.** Search text in a PDF, view **Thumbnails and Contents**, and switch between single-page and two-page views. Select **Edit PDF Pages** to rotate, delete, extract, split, merge, encrypt, or decrypt pages.
- **Open more file types.** Open e-books, emails, mind maps, diagrams, and archives in read-only mode. You can also edit plain-text files directly.

### Key features

- **Whiteboard AI image generation and creation.** Select **AI** on the **Whiteboard** toolbar to add text, image, and video nodes. After selecting a model and entering a prompt, select **Run** to generate an image. Connect sticky notes, images, or frames to edit images or create videos. Browse past results and select **Place on Whiteboard** to add them to your board.
- **Write and format notes.** Add note properties, images, tables, task lists, math formulas, and diagrams. Select text to change its color and background. Use full-width pages or focus mode, and export to PDF, Word, HTML, or long images split into sections.
- **Browse files anywhere.** Select **Open File** to open a supported document. Documents in a registered space open in that space; documents outside all spaces open in separate file browsing tabs. Save editable notes in place or select **Save as**. Select **Return to workspace** to restore your previous workspace, then press **Ctrl+Shift+B** to go back to the same tabs and reading position. Scroll the mouse wheel over the title bar to switch tabs.
- **Organize spaces and find content fast.** Use separate spaces for work and personal files, or drag a folder onto **+** to add a space. Search across notes and PDFs, and use favorites, pins, bookmarks, **Outline**, and the document map to move quickly.
- **Draw on whiteboards in split view.** Select **Whiteboard** to add sticky notes, shapes, and arrows. View notes and whiteboards side by side in up to four panes. Drag or pin dialogs, whiteboard panels, and viewer windows.
- **Generate and process 3D models.** Generate models with TRELLIS.2, Pixal3D, or Hunyuan. Pixal3D and cloud Hunyuan support multiple input views. Import GLB, OBJ, or STL, then create a new OBJ with quad remeshing. The original model stays unchanged.

## Download and start

### Install FreeFolio

1. Open the [latest FreeFolio download page](https://github.com/OUBIGFA/FreeFolio/releases/latest).
2. On Windows x64, download the installer whose name ends in `-Setup.exe`.
3. Open the downloaded file.
4. Follow the instructions on the screen to install FreeFolio.

### Get started

Open FreeFolio.

1. To create a note, select **+** above the file list.
2. To create a space, select **+** in the space bar, or drag a folder onto **+**.
3. To open a document in a space, select its name in the file list.
4. To open a file outside a space, select **Open File**.
5. Select **Return to workspace** or **Close Document** when you finish.

FreeFolio saves notes automatically by default. If you turn off **Settings → Writing → Autosave**, save your changes manually.

## Options

- **Use OneBot and AI image generation.** Add your AI service (including image or video services) or sign in with your ChatGPT account in **Settings → OneBot**. Ask OneBot questions about notes and PDFs in the current space with cited sources, or generate and edit images and videos directly on the whiteboard.
- **Sync notes across computers.** Connect GitHub in **Settings → GitHub Sync**, or connect WebDAV and S3 in **Settings → Cloud Sync**. Enable cloud content encryption if needed. One space can use all three services. Sync stays off by default, handles only selected spaces, and does not start when enabled.
- **Customize appearance and writing.** Change the theme, font, line spacing, page width, sidebar position, typewriter scrolling, and focus mode in **Settings → Appearance** and **Settings → Writing**.
- **Install whiteboard fonts.** Select **Download and Install** in **Settings → Appearance → Whiteboard fonts**, or open the download panel from whiteboard text properties. Fonts install for your current system user and work in other apps. Apps that are already open may need a restart.
- **Transcribe audio.** Open **Common actions → Audio transcription** and choose a downloaded local model or a OneBot online model. Review and edit the result before inserting it into a note. Local transcription needs no ComfyUI; online transcription sends audio to the service and may incur charges.
- **Back up a space.** Open **Common actions → Workspace backup and restore** to create a backup, with an optional password. Restore creates a new folder and leaves the original space unchanged. Backups exclude app settings and attachments referenced from outside the space.

### Quick tips

- **Drag a folder to create a space.** Drag any folder from your computer directly onto **+** in the bottom space bar to create a new space right away.
- **Select whiteboard items to generate images.** Select sticky notes, images, or frames on the **Whiteboard**, then click **AI Image**, **AI Text**, or **AI Video** above the selection to create and connect a node automatically.
- **Turn read-only office files into notes.** While viewing a Word, Excel, or PowerPoint file, select **Save as an Editable Markdown Copy** to annotate and edit without changing the original file.
- **Open a file without adding a space.** Select **Open File** and choose a document outside all spaces to open a separate tab. Select **Return to workspace** when done. Documents in a registered space open directly in that space.
- **Drop files into OneBot for edits.** Drag a file or image into OneBot to request text edits, and preview the changes before applying them.

## Notes

- **Offline and online use.** FreeFolio stores your notes and files on your computer, so reading, writing, and whiteboards work offline. Cloud AI, cloud sync, update checks, and model or font downloads require an internet connection.
- **Opt-in sync and read-only files.** Cloud sync stays off until you turn it on for selected spaces. FreeFolio opens office files, e-books, and archives in read-only mode and does not modify the original file.
- **Recent documents and automatic backups.** **Settings → General → Show recent documents** stays off by default. When enabled, it shows up to six recent files from the current space. Automatic backups also stay off by default and need FreeFolio to remain running.
- **3D requirements.** Download local models and the remeshing tool as needed. Local 3D generation needs compatible ComfyUI, hardware, and compliance with each model's license. Windows previews use GPU acceleration when available and otherwise use the CPU. Previews support static meshes, without full material effects or animation. Remeshing discards the original UV coordinates, materials, and textures. Cloud generation may incur charges.
- **Whiteboard font changes.** The installer excludes whiteboard fonts; missing fonts fall back to system fonts. Previously downloaded fonts need a manual install action. FreeFolio does not install old cached fonts automatically. Formula fonts are unchanged.
- **Updates and plugins.** On Windows, open **Settings → Update**. Select **Check for Updates**. When an update is available, select **Download and Install**. If the installer has already downloaded, select **Install and Restart**. On other platforms, builds without a signed update feed link to the download page. The plugin marketplace is unavailable.

## Sources and license

FreeFolio uses ArcMD as its base and follows the MIT License.

[ArcMD](https://github.com/Ciao1019/ArcMD) · [MIT License](LICENSE) · [Third-party credits](third_party/README.md)
