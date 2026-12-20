package model3d

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
)

// ValidateAsset checks generated files before writing them. Archives are retained
// as archives, never extracted into the user's notes or executed.
func ValidateAsset(format string, data []byte) error {
	if len(data) == 0 || len(data) > MaxBytes {
		return errors.New("3D output is empty or too large")
	}
	switch format {
	case "glb":
		return Validate(data)
	case "stl":
		if len(data) >= 84 && uint64(binary.LittleEndian.Uint32(data[80:84]))*50+84 == uint64(len(data)) {
			return nil
		}
		if bytes.HasPrefix(bytes.TrimSpace(data), []byte("solid")) && bytes.Contains(data, []byte("facet normal")) {
			return nil
		}
	case "fbx":
		if bytes.HasPrefix(data, []byte("Kaydara FBX Binary  \x00")) || bytes.HasPrefix(bytes.TrimSpace(data), []byte("; FBX")) {
			return nil
		}
	case "obj", "usdz", "3mf":
		if format == "obj" && !bytes.HasPrefix(data, []byte("PK")) {
			if IsOBJ(data) {
				return nil
			}
			break
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		found := false
		var size uint64
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "../") || path.Clean(f.Name) != strings.TrimSuffix(f.Name, "/") || strings.ContainsAny(f.Name, "\\:") || f.Mode()&fs.ModeSymlink != 0 || !f.Mode().IsRegular() && !f.FileInfo().IsDir() {
				return errors.New("unsafe 3D archive path")
			}
			if f.UncompressedSize64 > 256<<20 || size > 512<<20-f.UncompressedSize64 {
				return errors.New("3D archive exceeds limits")
			}
			size += f.UncompressedSize64
			ext := strings.ToLower(path.Ext(f.Name))
			if format == "3mf" && f.Name == "3D/3dmodel.model" {
				entry, err := f.Open()
				if err != nil {
					return err
				}
				model, readErr := io.ReadAll(io.LimitReader(entry, 1<<20))
				closeErr := entry.Close()
				if readErr != nil {
					return readErr
				}
				if closeErr != nil {
					return closeErr
				}
				if !bytes.Contains(model, []byte("<model")) || !bytes.Contains(model, []byte("<resources")) || !bytes.Contains(model, []byte("<build")) {
					return errors.New("3MF model XML is invalid")
				}
				found = true
			}
			if format == "obj" && ext == ".obj" || format == "usdz" && (ext == ".usd" || ext == ".usdc" || ext == ".usda") {
				found = true
			}
		}
		if found {
			return nil
		}
	case "step":
		text := strings.TrimSpace(string(data))
		if strings.HasPrefix(text, "ISO-10303-21;") && strings.Contains(text, "END-ISO-10303-21;") {
			return nil
		}
	}
	return errors.New("3D service returned an invalid " + format + " file")
}
