# Cloud sync

Open Settings → Cloud sync. Open the WebDAV or S3 connection tab, enter your
endpoint and account, and choose **Save sync settings** followed by **Test connection**.
The tabs only choose which connection to edit or test. Each service has its own
enable switch; WebDAV and S3 can both be enabled. The service switches save
immediately and share the spaces, schedule and encryption settings below.
Remote services require HTTPS. HTTP is accepted only for a loopback service on the same computer.
Certificate verification stays enabled and credential-bearing redirects are not
followed.

The **Enable cloud sync** switch saves immediately in both Settings and the
sidebar menu. Turning it off persists across restarts and pauses all enabled cloud
services. If saving fails, the switch returns to its previous state and the error
remains visible. Turning it on does not start a sync.

Enable the spaces you want to synchronize. Give each a remote folder name.
On another computer, select its corresponding local space and use the same
remote folder. Data lives below the connection's `FreeFolio` directory. Neither
computer has to share the other's local space ID or filesystem path.

The same space can use GitHub, WebDAV and S3 together. Cloud sync visits every
enabled service in sequence and keeps a separate baseline for each destination.
Configuring another service does not reset the existing destination's baseline.
A service failure is reported without skipping the other enabled service. Progress,
conflicts and recovery choices name the service; an explicit conflict or overwrite
choice applies only to its original destination.

The sidebar **Sync now** button opens a menu of the active space's enabled
GitHub, WebDAV and S3 services. Choosing one synchronizes only that service and
space; opening the menu does not start a transfer. Cloud services appear only
when cloud sync is on and the active space is selected. The menu also retains
cancellation and cloud problem-resolution actions. Settings and automatic cloud
sync continue to visit all selected spaces and enabled services.

Git and cloud file operations run in sequence to protect local files. An automatic
job waits for the active operation and keeps its schedule. A manual operation
asked to run during another transfer reports that it is busy; no configuration
needs to be disabled. Enabling a service or saving settings does not start a sync.

**Sync now** transfers notes and attachments in both directions. Files larger
than 64 MiB are refused with an error. Hidden folders, FreeFolio internal history,
configuration files, credentials, temporary content and generated conflict copies
are excluded. Symbolic links are refused. A remote folder should be dedicated to
one logical space; do not map unrelated local spaces to the same folder.

Automatic sync is off by default. When enabled, choose an interval or a daily
time, an optional daily limit, retry count, and whether to sync on startup. Saves
schedule an additional sync after 15 seconds without another save. These choices
belong to the current computer. The app must remain running for automatic sync.
Closing to the tray keeps the app running; quitting cancels an active transfer.

The engine compares files with the last successful shared baseline. It skips
unchanged remote content when the service supplies a stable ETag. Replacements
and deletions use conditional requests against that ETag. A service that cannot
provide a strong ETag can receive new files, but existing files are not silently
overwritten or deleted.

The status shows the current scan, remote directory or file, and the number of
files already checked. A completed check with no transfers, conflicts or skipped
files shows **Up to date**. Sync still checks remote directory listings: it cannot
assume another computer has made no changes. Upload response ETags are saved
immediately. When a listing omits ETags, conditional GETs can validate cached
content with a 304 response without downloading it again. A service without
usable validators can still require full content reads.

Remote inventories reuse the strategies in rclone v1.76.0: S3 lists the whole
space prefix through paginated `ListObjectsV2` requests, without a delimiter;
WebDAV lists up to four directories concurrently with `Depth: 1`. This reduces
network round trips for S3 and overlaps waiting for independent WebDAV directories.
It does not skip checking for changes made by other clients. An incomplete page,
repeated pagination token, invalid path or failed directory stops the inventory
before any file changes are applied. A WebDAV scan failure cancels its other
requests. Local HTTP tests cover 64 S3 folders in one listing request and enforce
the four-request WebDAV limit; these are request counts, not hosted-service
speed measurements.

Canceling a run shows **Sync canceled** and does not schedule a failure retry.
Confirmed files retain their baselines, so canceling a later check does not
discard earlier verification work. Scheduled sync remains enabled. Connections
time out after 30 seconds without traffic. The overall run is limited to ten
minutes with one service selected, or twenty minutes with both services selected.
These timeouts report a failure instead of leaving a stalled transfer indefinitely
busy. Completed transfers and recovery copies remain in place.

Markdown and `.arcmd` retain a local common-content ancestor. Disjoint block edits
merge automatically. Overlapping paragraphs, metadata, delete/edit conflicts,
unsupported files and missing pre-upgrade ancestors retain explicit conflicts.
Merge writes keep local and remote recovery copies, check active edits and local
bytes, and use the remote ETag. Partial failures do not advance the common baseline.
New ancestors use the configured content encryption.

When both copies changed and cannot merge cleanly, the local original stays intact and the remote content
is saved beside it as `name (同步冲突 <digest>).md` (or the attachment's extension).
The settings page lists conflicts and offers **Keep local version** and
**Use remote version**. A remote deletion is labeled separately. A decision is
bound to the remote version shown; a later remote change requires another sync.
Conflict copies remain available for inspection and manual merging.

If a remote version check fails, Settings → Cloud sync offers **Recheck and sync**.
This reads remote content again without relying on cached validators, retains the
common baseline, and exposes conflicting files for an explicit version choice.
Choosing a conflict version also verifies current content before applying it.
Different listing and download validators no longer block a write when the bytes
are unchanged; the write still uses the fresh download validator. Failures include
the affected relative file path. Authentication errors offer account/key settings,
folder errors offer remote-folder settings, and network/storage errors explain the
required corrective action. The sidebar issue button opens these recovery actions.
Version and permission failures do not queue the same automatic retry.

When a version check keeps failing, the same settings section also offers
**Prefer cloud version** and **Prefer local version** for the failed space.
The confirmation names that space and the replacement direction. This is a
single recovery run, following [rclone v1.76.0 bisync resync-mode](https://github.com/rclone/rclone/blob/v1.76.0/docs/content/bisync.md#resync-mode):
different files at the same path use the chosen side; files present on only one
side are kept and copied to the other side. Other selected spaces are untouched.
Changing the destination or space folder invalidates the old recovery choice.

Recovery reads current remote content without cached validators and preserves
the replaced content before writing. Explicit uploads bypass unusable conditional
write validators, then download and compare the stored bytes before advancing
the baseline. This cannot provide atomic protection against another writer on a
service with unusable validators; normal sync retains conditional writes.
Local replacements keep recovery copies, and protected or concurrently changed
local files are skipped. Failure, cancellation or a failed preflight never queues
the overwrite direction for an automatic retry. Subsequent normal runs remain
bidirectional and use their updated common baseline.

Before replacing or deleting a local file, FreeFolio writes a recovery copy under
the application's `sync-state/backups` directory. **Open recovery backups** opens
that directory. Local recovery copies are not automatically deleted. Local
deletions also create a FreeFolio trash copy and use the system recycle bin; a
recycle failure leaves the original file in place. Remote overwrites and deletes
keep the previous bytes in `.freefolio-history`, subject to the configured retention
count. A file being edited, composed with an input method, conflicted, or marked
read-only is skipped before an incoming write.

Optional content encryption uses PBKDF2-HMAC-SHA256 and AES-256-GCM. Enter the same
content password on each computer. File names and folder structure remain
visible. Enabling encryption also encrypts existing unchanged files on a subsequent
sync; previous recovery backups can retain their earlier plaintext form. A lost
content password cannot be recovered.

Connection settings live in version 2 of the application's `sync.json`. Version 1
settings migrate with only their original service selected, preserving the master
switch, credentials and existing baseline. Migration never enables another service.
Passwords and secret keys are stored separately under `credentials/`, with owner-only
permissions where supported. Windows protects those credential values with
DPAPI for the current user. On other platforms they use the same owner-only
credential files as the existing AI key store. Credentials and local settings
never enter a document space or remote sync payload.

The automated tests use local HTTP WebDAV/S3 servers, documented AWS signature
vectors, two independent document directories, and encrypted fixtures. They do
not certify every hosted service or replace testing an actual account's endpoint,
permissions and ETag support.

## Why not skip the remote inventory?

An unchanged local folder or a client-maintained index cannot prove that another
application has not edited, added or deleted remote files. Reliable change-only
queries need the service to maintain a change history:

| Approach | Benefit | Compatibility and decision |
| --- | --- | --- |
| [rclone recursive listing and parallel walking](https://github.com/rclone/rclone/tree/v1.76.0/fs/walk) | Fewer S3 listing calls; bounded parallel WebDAV requests | Adapted here; preserves ordinary WebDAV/S3 files and existing guarded writes. |
| [WebDAV collection sync (RFC 6578)](https://datatracker.ietf.org/doc/html/rfc6578) | `sync-token` and `sync-collection` return changes since a prior cursor | Requires explicit server support, including coverage of child collections. Invalid tokens require rebuilding the inventory. Not enabled without capability support. |
| [Joplin Server delta sync](https://joplinapp.org/help/dev/spec/server_delta_sync/) | Server-side change events, deletions and resumable cursors | Requires Joplin Server's API and data model; its [plain WebDAV driver](https://github.com/laurent22/joplin/blob/dev/packages/lib/file-api-driver-webdav.js) still inventories files. Not a replacement library for FreeFolio's ordinary-file transport. |

The current implementation adds no server, remote index file or metadata format
and does not assume a directory's ETag covers changes to every descendant.
