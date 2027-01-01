package localresource

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
)

type installedVersion struct {
	PackFile
	Version string
}

type versionTable map[string]installedVersion

var resourceVersions sync.Map
var activationLock sync.Mutex

var legacyBobVersions = []installedVersion{
	{Version: "1.4", PackFile: PackFile{RelPath: "bob-1.4-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.4/bob-linux-x86_64", SHA: "2a3dd9dfe9662a1d1102e6c570ca616c8ec1fc40fb0a387c3bdc3e0955964b2f", Size: 1232658}},
	{Version: "1.3.3", PackFile: PackFile{RelPath: "bob-1.3.3-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.3.3/bob-linux-x86_64", SHA: "4dddf1efefe726e28ce609f941261d51837717cc09961dfd063032f098e5d7d0", Size: 1249792}},
	{Version: "1.3.2", PackFile: PackFile{RelPath: "bob-1.3.2-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.3.2/bob-linux-x86_64", SHA: "9212bc7411080f0880584c9f9f05c652a9970831685c6d01a7e5c534b813fc68", Size: 1265689}},
	{Version: "1.3.1", PackFile: PackFile{RelPath: "bob-1.3.1-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.3.1/bob-linux-x86_64", SHA: "194acbf78ad2765b30da6ff67eefb4c1f3aa0c3e109a03acf673591685595896", Size: 1273785}},
	{Version: "1.3", PackFile: PackFile{RelPath: "bob-1.3-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.3/bob-linux-x86_64", SHA: "fa9dfb012445d6ab010b5dea0eb769cd670c84f156440b87eafbb2426641693a", Size: 1253449}},
	{Version: "1.0.3", PackFile: PackFile{RelPath: "bob-1.0.3-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.0.3/bob-linux-x86_64", SHA: "ebcb7e79f46af209b80297e2a1a88e5ee8f0501f206c194c0f1b3a894f70bc2a", Size: 1105600}},
	{Version: "1.0.2", PackFile: PackFile{RelPath: "bob-1.0.2-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.0.2/bob-linux-x86_64", SHA: "052839be3beac0a58e55f1e5ab971eaac10d49d6c1c9f2dffc4448f7409ce711", Size: 1105600}},
	{Version: "1.0.1", PackFile: PackFile{RelPath: "bob-1.0.1-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.0.1/bob-linux-x86_64", SHA: "0fa36bc59cf6885620d5522a4987cd3e95e4d81547514da7076b2edf15b36123", Size: 1150624}},
	{Version: "1.0", PackFile: PackFile{RelPath: "bob-1.0-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v1.0/bob-linux-x86_64", SHA: "a965280424509ab4ab46292edb17ef8ce1f5d0b074f13e9233a7c71bbe4492c7", Size: 1121888}},
	{Version: "0.1.10", PackFile: PackFile{RelPath: "bob-0.1.10-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v0.1.10/bob-linux-x86_64", SHA: "9eb178a38ede664475ca8f418aff7edff4cf656fd2012c720fd19670e1b212fb", Size: 1109488}},
	{Version: "0.1.9", PackFile: PackFile{RelPath: "bob-0.1.9-linux-x86_64", URL: "https://github.com/Bndrwe/bob/releases/download/v0.1.9/bob-linux-x86_64", SHA: "2be37de18483e1bb33d3e5256698207c286d5d75ef07cc548508a49b7e645fb5", Size: 1105392}},
}

var legacyThreeVersions = []installedVersion{
	{Version: "0.187.0", PackFile: PackFile{RelPath: "three-0.187.0.tgz", URL: "https://registry.npmjs.org/three/-/three-0.187.0.tgz", SHA: "ff540832ded0cfe919764d24a3d88f3e2a05f23303f876423e4f893841e90728", Size: 4795351}},
}

var legacyOpenClareVersions = []installedVersion{
	{Version: "0.46.2", PackFile: PackFile{RelPath: "openclare-capi-0.46.2-linux-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.2/openclare-capi-0.46.2-linux-x64.tar.gz", SHA: "6de753c547cb3ad4810934298e04d17b196240dfd5378d04367794fd044be8e8", Size: 2343894}},
	{Version: "0.46.2", PackFile: PackFile{RelPath: "openclare-capi-0.46.2-macos-arm64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.2/openclare-capi-0.46.2-macos-arm64.tar.gz", SHA: "1cd0d05ca5ba47ffbb3cfcb653472fd625e619d171fc8ec4e5eea4c7ff5b29aa", Size: 1804822}},
	{Version: "0.46.2", PackFile: PackFile{RelPath: "openclare-capi-0.46.2-macos-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.2/openclare-capi-0.46.2-macos-x64.tar.gz", SHA: "3d1bcc5779c50f80b629ca79dd9c156dfee36941fc51b33bf701a54ea3db04ba", Size: 2227288}},
	{Version: "0.46.2", PackFile: PackFile{RelPath: "openclare-capi-0.46.2-windows-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.2/openclare-capi-0.46.2-windows-x64.tar.gz", SHA: "229c34951611d724eb0af6914c1434004f437664d1fb28c5f07f047c27cc15b7", Size: 2376111}},
	{Version: "0.46.1", PackFile: PackFile{RelPath: "openclare-capi-0.46.1-linux-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.1/openclare-capi-0.46.1-linux-x64.tar.gz", SHA: "973c770e8b0c93f07b67a6e80f9bbbf827ffa539934a1bc554ce48b59b071581", Size: 2348052}},
	{Version: "0.46.1", PackFile: PackFile{RelPath: "openclare-capi-0.46.1-macos-arm64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.1/openclare-capi-0.46.1-macos-arm64.tar.gz", SHA: "cd3111f3d9f1f813dca544834d5b6ffcf9d530bcd02bfcca0a4db4254cd9e38b", Size: 1802694}},
	{Version: "0.46.1", PackFile: PackFile{RelPath: "openclare-capi-0.46.1-macos-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.1/openclare-capi-0.46.1-macos-x64.tar.gz", SHA: "aed725a1a25d27cd6d9b071754c38702a9476c71b79c874ef1ccb7eb41856520", Size: 2227015}},
	{Version: "0.46.1", PackFile: PackFile{RelPath: "openclare-capi-0.46.1-windows-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.46.1/openclare-capi-0.46.1-windows-x64.tar.gz", SHA: "4206d0f62ae8f2306cadd98cd6ef6c8b5c57a74fd0864bfda64b99a64db7398c", Size: 2376645}},
	{Version: "0.44.2", PackFile: PackFile{RelPath: "openclare-capi-0.44.2-linux-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.44.2/openclare-capi-0.44.2-linux-x64.tar.gz", SHA: "c59fa23def688a10f243df4e1cb656add096ddee1b177700f36fe1014dcb9478", Size: 2296260}},
	{Version: "0.44.2", PackFile: PackFile{RelPath: "openclare-capi-0.44.2-macos-arm64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.44.2/openclare-capi-0.44.2-macos-arm64.tar.gz", SHA: "e4bc3ad1cf1f14d103b5b5dcd460463d226afe9695d619b120656aa8b7e21a63", Size: 1750368}},
	{Version: "0.44.2", PackFile: PackFile{RelPath: "openclare-capi-0.44.2-macos-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.44.2/openclare-capi-0.44.2-macos-x64.tar.gz", SHA: "77071cf7f01e5132afcc296e071b9f02e8b40f5fb58867f1bc14bd20b3d94685", Size: 2176035}},
	{Version: "0.44.2", PackFile: PackFile{RelPath: "openclare-capi-0.44.2-windows-x64.tar.gz", URL: "https://github.com/marcgardent/openclare/releases/download/v0.44.2/openclare-capi-0.44.2-windows-x64.tar.gz", SHA: "7434e007d02300eb8797a810bedffc2eeed324a1517fc820b46a93b1a554ec86", Size: 2313067}},
}

var legacyScultaVersions = []installedVersion{
	{Version: "0.5.1", PackFile: PackFile{RelPath: "sculta-windows-x86_64.zip", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.5.1/sculta-windows-x86_64.zip", SHA: "34cb428eb7bfc8f0e9391e2efd12511395beeaa3183711d9cf2ead05947faf47", Size: 7083116}},
	{Version: "0.5.1", PackFile: PackFile{RelPath: "sculta-linux-x86_64-musl.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.5.1/sculta-linux-x86_64-musl.tar.gz", SHA: "21dab1a66b001a521b266c1b82877d50501f5e684f0ff15185d5ae989104d10d", Size: 6748125}},
	{Version: "0.5.1", PackFile: PackFile{RelPath: "sculta-linux-aarch64-musl.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.5.1/sculta-linux-aarch64-musl.tar.gz", SHA: "0e2cc8826fbde80d574904ae45d0b5c75a0caa07cf60f386275ad9edf77e4a6f", Size: 5829950}},
	{Version: "0.5.1", PackFile: PackFile{RelPath: "sculta-macos-x86_64.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.5.1/sculta-macos-x86_64.tar.gz", SHA: "d4dc8c96ecd2ee7f537faac6452457b242644ac4697608940a7555526304956e", Size: 6315092}},
	{Version: "0.5.1", PackFile: PackFile{RelPath: "sculta-macos-aarch64.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.5.1/sculta-macos-aarch64.tar.gz", SHA: "2b716db7aa8a5c8d9ea62dedef3061edc72f3fa901c6db7712acef8a886c61db", Size: 5618962}},
	{Version: "0.4.7", PackFile: PackFile{RelPath: "sculta-windows-x86_64.zip", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.4.7/sculta-windows-x86_64.zip", SHA: "e3219806d314595138a8cba5ab9cbee6c8dc3f2d212ceaa5bbff75808eb30eea", Size: 4034554}},
	{Version: "0.4.7", PackFile: PackFile{RelPath: "sculta-linux-x86_64-musl.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.4.7/sculta-linux-x86_64-musl.tar.gz", SHA: "6372c368ff2fd2c5525d400ef1746ea8765617c0c0f701809933027d6d107f29", Size: 3865786}},
	{Version: "0.4.7", PackFile: PackFile{RelPath: "sculta-linux-aarch64-musl.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.4.7/sculta-linux-aarch64-musl.tar.gz", SHA: "214a9b47ebfdcca1d7e2f16b012c8f73300663c81f85b783384d12f1ae4e532d", Size: 3349907}},
	{Version: "0.4.7", PackFile: PackFile{RelPath: "sculta-macos-x86_64.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.4.7/sculta-macos-x86_64.tar.gz", SHA: "df10df3d161469af1540b35d14dcd3450871097845d17a4dda5904c4a93af9cc", Size: 3597185}},
	{Version: "0.4.7", PackFile: PackFile{RelPath: "sculta-macos-aarch64.tar.gz", URL: "https://github.com/wrong-nebula/sculta/releases/download/v0.4.7/sculta-macos-aarch64.tar.gz", SHA: "5dad2c36edd2341759995ee164d1462e0f54d67aeedbf73d1cc2a4467e7ae554", Size: 3163296}},
}

func versionsPath(root, config string) string {
	return filepath.Join(config, "resource-versions", fmt.Sprintf("%x.json", sha256.Sum256([]byte(filepath.Clean(root)))))
}

func (item Resource) packFile() PackFile {
	return PackFile{RelPath: item.File, Size: item.Size, URL: item.URL, SHA: item.SHA}
}

func (file PackFile) versionKey() string {
	return file.RelPath + "@" + file.SHA
}

func (change fileUpdate) stagedName() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(change.next.versionKey())))
}

func readVersions(root string) versionTable {
	versions, _ := resourceVersions.Load(filepath.Clean(root))
	table, _ := versions.(versionTable)
	return table
}

func LoadVersions(root, config string) error {
	activationLock.Lock()
	defer activationLock.Unlock()
	data, err := os.ReadFile(versionsPath(root, config))
	versions := versionTable{}
	if err == nil {
		if err = json.Unmarshal(data, &versions); err != nil || versions == nil {
			return errors.New("invalid resource version list")
		}
		for _, entry := range versions {
			if !validDownload(entry.PackFile) || !filepath.IsLocal(entry.RelPath) {
				return errors.New("invalid installed resource")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if item, ok := BobRuntime(); ok {
		if _, found := versions[item.packFile().versionKey()]; !found {
			if _, err := os.Lstat(filepath.Join(root, item.File)); os.IsNotExist(err) {
				for _, legacy := range legacyBobVersions {
					if _, err := verifyExactFile(root, legacy.PackFile); err == nil {
						versions[item.packFile().versionKey()] = legacy
						break
					}
				}
			}
		}
	}
	if pack, ok := ThreePack(); ok && len(pack.Files) > 0 {
		library := pack.Files[0]
		if _, found := versions[library.versionKey()]; !found {
			if _, err := os.Lstat(filepath.Join(root, library.RelPath)); os.IsNotExist(err) {
				for _, legacy := range legacyThreeVersions {
					if _, err := verifyExactFile(root, legacy.PackFile); err == nil {
						versions[library.versionKey()] = legacy
						break
					}
				}
			}
		}
	}
	if pack, ok := OpenClarePack(); ok && len(pack.Files) > 0 {
		library := pack.Files[0]
		if _, found := versions[library.versionKey()]; !found {
			if _, err := os.Lstat(filepath.Join(root, library.RelPath)); os.IsNotExist(err) {
				for _, legacy := range legacyOpenClareVersions {
					if _, err := verifyExactFile(root, legacy.PackFile); err == nil {
						versions[library.versionKey()] = legacy
						break
					}
				}
			}
		}
	}
	if pack, ok := ScultaPack(); ok && len(pack.Files) > 0 {
		library := pack.Files[0]
		if _, found := versions[library.versionKey()]; !found {
			if _, err := verifyExactFile(root, library); err != nil {
				for _, legacy := range legacyScultaVersions {
					if legacy.RelPath != library.RelPath {
						continue
					}
					if _, err := verifyExactFile(root, legacy.PackFile); err == nil {
						versions[library.versionKey()] = legacy
						break
					}
				}
			}
		}
	}
	resourceVersions.Store(filepath.Clean(root), versions)
	return nil
}

func saveVersions(root, config string, versions versionTable) error {
	data, err := json.Marshal(versions)
	if err != nil {
		return err
	}
	file := versionsPath(root, config)
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	if err = fsutil.WriteFileAtomic(file, data, 0600); err != nil {
		return err
	}
	resourceVersions.Store(filepath.Clean(root), versions)
	return nil
}

func MigrateVersions(fromDir, toDir, config string) error {
	if len(readVersions(fromDir)) == 0 {
		return nil
	}
	if err := LoadVersions(toDir, config); err != nil {
		return err
	}
	activationLock.Lock()
	defer activationLock.Unlock()
	versions := maps.Clone(readVersions(toDir))
	for key, entry := range readVersions(fromDir) {
		if previous, found := versions[key]; found && previous.SHA != entry.SHA {
			if _, err := os.Lstat(filepath.Join(toDir, previous.RelPath)); !os.IsNotExist(err) {
				return fmt.Errorf("destination version conflict: %s", previous.RelPath)
			}
		}
		versions[key] = entry
	}
	return saveVersions(toDir, config, versions)
}

func activeVersion(root string, base PackFile) installedVersion {
	if versions := readVersions(root); len(versions) > 0 {
		if entry, found := versions[base.versionKey()]; found && filepath.Dir(entry.RelPath) == filepath.Dir(base.RelPath) {
			return entry
		}
	}
	return installedVersion{PackFile: base}
}

func ActiveResource(root string, item Resource) Resource {
	version := activeVersion(root, item.packFile())
	if version.SHA == item.SHA {
		return item
	}
	if item.ID == "onnxruntime" {
		item.Name = "ONNX Runtime " + version.Version + " CPU"
		previous, _, _ := strings.Cut(strings.TrimPrefix(item.File, "onnxruntime-"), "-")
		item.member = strings.Replace(item.member, previous, version.Version, 1)
	} else if item.ID == "sherpa-onnx-asr" {
		item.Name = "sherpa-onnx " + version.Version + " CPU"
	} else if item.ID == "bob" || item.ID == "autoremesher" || item.ID == "f3d" {
		item.Name = strings.Fields(item.Name)[0] + " " + version.Version
	}
	item.File, item.URL, item.Size, item.SHA = version.RelPath, version.URL, version.Size, version.SHA
	return item
}

func ActivePack(root string, pack ResourcePack) ResourcePack {
	if len(readVersions(root)) == 0 {
		return pack
	}
	pack.Files = slices.Clone(pack.Files)
	pack.Dependencies = slices.Clone(pack.Dependencies)
	for _, files := range [][]PackFile{pack.Files, pack.Dependencies} {
		for index, file := range files {
			active := activeVersion(root, file)
			files[index] = active.PackFile
			if pack.ID == "sculta" && active.Version != "" {
				pack.Name = "Sculta " + active.Version
				pack.LicenseURL = "https://github.com/wrong-nebula/sculta/blob/v" + active.Version + "/LICENSE"
				if newer("0.6.0", active.Version) {
					pack.License = "GPL-3.0-or-later"
				}
			}
		}
	}
	return pack
}

func (update ResourceUpdate) Pending(root string) bool {
	for _, change := range update.files {
		if activeVersion(root, change.base).SHA != change.next.SHA {
			return true
		}
	}
	return false
}

func (update ResourceUpdate) Install(ctx context.Context, root, config string, progress func(int64), trash func(string) error) error {
	return update.install(ctx, root, config, resourceHTTPClient(2*time.Hour), progress, trash)
}

func (update ResourceUpdate) install(ctx context.Context, root, config string, client *http.Client, progress func(int64), trash func(string) error) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(config) || len(update.files) == 0 || trash == nil {
		return errors.New("invalid resource update")
	}
	stage := filepath.Join(root, ".freefolio-updates")
	if err := os.MkdirAll(stage, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(stage); err != nil || !info.IsDir() {
		return errors.New("invalid update directory")
	}
	if progress == nil {
		progress = func(int64) {}
	}
	var done int64
	for _, change := range update.files {
		file := change.next
		if !validDownload(file.PackFile) || !filepath.IsLocal(file.RelPath) {
			return errors.New("invalid resource update file")
		}
		if activeVersion(root, change.base).SHA != file.SHA {
			err := downloadFile(ctx, filepath.Join(stage, change.stagedName()), file.URL, file.Size, file.SHA, client, func(received int64) { progress(done + received) })
			if err != nil {
				return err
			}
		}
		done += file.Size
		progress(done)
	}
	activationLock.Lock()
	defer activationLock.Unlock()
	return update.activate(ctx, root, config, stage, trash)
}

func (update ResourceUpdate) activate(ctx context.Context, root, config, stage string, trash func(string) error) (result error) {
	versions := maps.Clone(readVersions(root))
	if versions == nil {
		versions = versionTable{}
	}
	var changes []fileUpdate
	for _, change := range update.files {
		current := activeVersion(root, change.base)
		if current.SHA == change.next.SHA {
			continue
		}
		if current != change.current {
			return errors.New("installed version changed during download")
		}
		if _, err := verifyExactFile(root, current.PackFile); err != nil {
			return err
		}
		staged := change.next.PackFile
		staged.RelPath = change.stagedName()
		if _, err := verifyExactFile(stage, staged); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		changes = append(changes, change)
		versions[change.base.versionKey()] = change.next
	}
	if len(changes) == 0 {
		return nil
	}
	backup, err := os.MkdirTemp(root, ".freefolio-previous-*")
	if err != nil {
		return err
	}
	var moved []fileUpdate
	published := 0
	committed := false
	defer func() {
		if committed {
			return
		}
		for index, change := range slices.Backward(moved) {
			path := filepath.Join(root, change.next.RelPath)
			if index < published {
				result = errors.Join(result, os.Rename(path, filepath.Join(stage, change.stagedName())))
			}
			result = errors.Join(result, os.Rename(filepath.Join(backup, change.stagedName()), filepath.Join(root, change.current.RelPath)))
		}
		_ = os.Remove(backup)
	}()
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		oldPath := filepath.Join(root, change.current.RelPath)
		if err := os.Rename(oldPath, filepath.Join(backup, change.stagedName())); err != nil {
			return err
		}
		moved = append(moved, change)
		if err := publishDownload(filepath.Join(stage, change.stagedName()), filepath.Join(root, change.next.RelPath)); err != nil {
			return err
		}
		published++
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := saveVersions(root, config, versions); err != nil {
		return err
	}
	committed = true
	for _, change := range changes {
		_ = os.Remove(filepath.Join(stage, change.stagedName()))
	}
	_ = os.Remove(stage)
	if err := trash(backup); err != nil {
		return fmt.Errorf("updated, previous files retained at %s: %w", backup, err)
	}
	return nil
}
