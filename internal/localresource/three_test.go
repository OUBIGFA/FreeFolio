package localresource

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/OUBIGFA/FreeFolio/internal/model3d"
)

func TestThreeModelReal(t *testing.T) {
	root := os.Getenv("FREEFOLIO_THREE_TEST_ROOT")
	if root == "" {
		t.Skip("set FREEFOLIO_THREE_TEST_ROOT for the official Three.js and Deno packages")
	}
	ctx := context.Background()
	script := `const { RoundedBoxGeometry } = await import('three/addons/geometries/RoundedBoxGeometry.js')
const geometry = new RoundedBoxGeometry(1,2,3,2,0.1)
const material = new THREE.MeshStandardMaterial({color:0x4386b1,metalness:0.3})
scene.add(new THREE.Mesh(geometry,material))`
	request := ThreeRequest{Script: script}
	for _, format := range []string{"glb", "obj", "stl", "glb"} {
		request.Format = format
		data, err := ThreeModel(ctx, root, request)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		stats, err := model3d.Stats(ctx, data)
		if err != nil || stats.Faces == 0 {
			t.Fatalf("%s: %+v %v", format, stats, err)
		}
		t.Logf("%s %d bytes %d faces", format, len(data), stats.Faces)
		request = ThreeRequest{Script: "input.rotation.y = 0.5; scene.add(input)", Reference: data, InputFormat: format}
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	mapped := ThreeRequest{Script: "scene.add(new THREE.Mesh(new THREE.BoxGeometry(),new THREE.MeshStandardMaterial({map:await texture(images[0])})))", Images: []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(picture.Bytes())}}
	for index := range 2 {
		data, err := ThreeModel(ctx, root, mapped)
		if err != nil || !bytes.Contains(data, picture.Bytes()) {
			t.Fatalf("texture pass %d: %v", index, err)
		}
		if _, err = model3d.Parse(data); err != nil {
			t.Fatal(err)
		}
		mapped = ThreeRequest{Script: "scene.add(input)", Reference: data, InputFormat: "glb"}
	}
	for _, bad := range []string{"scene.clear()", "throw new Error('bad model')", "await Deno.readTextFile('../private.txt')", "await fetch('http://127.0.0.1:1')"} {
		_, err := ThreeModel(ctx, root, ThreeRequest{Script: bad})
		if err == nil || !strings.Contains(err.Error(), "Three.js") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}
