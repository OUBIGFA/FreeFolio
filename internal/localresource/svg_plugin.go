package localresource

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const svgPluginRevision = "57784b1a1717bb9ed30959dd6fbf716a60faa065"

var svgPluginArchive = PackFile{RelPath: "comfyui/plugins/unlimited-svg-" + svgPluginRevision + ".zip", URL: "https://github.com/jtydhr88/ComfyUI-UnlimitedSVG/archive/" + svgPluginRevision + ".zip", Size: 266288, SHA: "3b42009153d02fd52555be3c2676aa8f7090b54204fa62698cd7724144f70c84"}

func svgPluginDir(root string) string {
	return filepath.Join(root, "comfyui", "custom_nodes", "FreeFolio-UnlimitedSVG-"+svgPluginRevision)
}

// Upstream closes a truncated SVG and only logs a warning. Rejecting that result
// is necessary to keep a partial picture from being published as complete.
func strictSVGPlugin(source []byte) ([]byte, error) {
	old := "        logging.warning(\"SVG stopped at max_length; closed %d open elements. Increase max_length for the full image.\", open_tags)"
	if strings.Count(string(source), old) != 1 {
		return nil, errors.New("unexpected Unlimited-SVG component revision")
	}
	patched := strings.Replace(string(source), old, "        raise RuntimeError(\"SVG generation is incomplete; increase max_length and run again\")", 1)
	// A distinct node ID prevents a remote unpatched plugin from silently
	// accepting truncated output while FreeFolio assumes the strict contract.
	patched = strings.Replace(patched, `node_id="UnlimitedSVGImageToSVG"`, `node_id="FreeFolioUnlimitedSVG"`, 1)
	return []byte(patched), nil
}
func extractSVGPlugin(archive, dst string) error {
	if err := restoreSVGSource(archive, dst); err != nil {
		return err
	}
	if err := extractComfyPlugin(archive, dst, "ComfyUI-UnlimitedSVG-"+svgPluginRevision+"/", []string{"__init__.py", "nodes.py", "unlimited_svg.py", "deepencoder.py", "LICENSE"}); err != nil {
		return err
	}
	p := filepath.Join(dst, "nodes.py")
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	b, err = strictSVGPlugin(b)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0600)
}

// Accept only the original pinned file or our exact deterministic patch when
// retrying installation. An unrelated local edit is never overwritten.
func restoreSVGSource(archive, dst string) error {
	p := filepath.Join(dst, "nodes.py")
	st, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("SVG component is not a regular file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	r, err := z.Open("ComfyUI-UnlimitedSVG-" + svgPluginRevision + "/nodes.py")
	if err != nil {
		return err
	}
	defer r.Close()
	original, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return err
	}
	if bytes.Equal(b, original) {
		return nil
	}
	patched, err := strictSVGPlugin(original)
	if err != nil {
		return err
	}
	if !bytes.Equal(b, patched) {
		return errors.New("SVG component was modified; retained")
	}
	return os.WriteFile(p, original, 0600)
}
func SVGPluginInstalled(root, engineDir string) bool {
	layout, err := DetectComfyLayout(engineDir)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(svgPluginDir(root), ".freefolio-ready"))
	return err == nil && string(b) == layout.Python && isRegularFile(filepath.Join(svgPluginDir(root), "nodes.py"))
}
func InstallSVGPlugin(ctx context.Context, root, engineDir string) error {
	layout, err := DetectComfyLayout(engineDir)
	if err != nil {
		return err
	}
	if !layout.IsolatedPython {
		return errors.New("SVG requires ComfyUI's isolated Python environment")
	}
	archive, err := verifyPackFile(root, svgPluginArchive)
	if err != nil {
		return err
	}
	dst := svgPluginDir(root)
	if err = extractSVGPlugin(archive, dst); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dst, ".freefolio-ready"), nil, 0600); err != nil {
		return err
	}
	const check = `import importlib.util, pathlib, sys
sys.path.insert(0, sys.argv[1])
p = pathlib.Path(sys.argv[2])
spec = importlib.util.spec_from_file_location('freefolio_svg_check', p/'__init__.py', submodule_search_locations=[str(p)])
m = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = m
spec.loader.exec_module(m)
assert m.UnlimitedSVGLoader and m.UnlimitedSVGImageToSVG`
	if err = runVoicePython(ctx, layout, "-c", check, layout.Root, dst); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dst, ".freefolio-ready"), []byte(layout.Python), 0600)
}
func RemoveSVGPlugin(root string, trash func(string) error) error {
	archive, err := verifyPackFile(root, svgPluginArchive)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	dst := svgPluginDir(root)
	p := filepath.Join(dst, "nodes.py")
	patched, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = restoreSVGSource(archive, dst); err != nil {
		return err
	}
	err = removeComfyPlugin(root, svgPluginArchive, dst, "ComfyUI-UnlimitedSVG-"+svgPluginRevision+"/", trash)
	if err != nil {
		if _, stat := os.Stat(p); stat == nil {
			if restoreErr := os.WriteFile(p, patched, 0600); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
		}
	}
	return err
}
func restoreMigratedSVGPlugin(from, to string) error {
	archive, err := verifyPackFile(to, svgPluginArchive)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = extractSVGPlugin(archive, svgPluginDir(to)); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(svgPluginDir(from), ".freefolio-ready"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(b) > 32768 {
		return errors.New("invalid SVG component receipt")
	}
	return os.WriteFile(filepath.Join(svgPluginDir(to), ".freefolio-ready"), b, 0600)
}
