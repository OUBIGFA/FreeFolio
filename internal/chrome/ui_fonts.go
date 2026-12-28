package chrome

import (
	"embed"
	"sync"

	"github.com/OUBIGFA/FreeFolio/internal/chrome/ui"
)

//go:embed fonts/*.ttf fonts/*-OFL.txt
var interfaceFonts embed.FS

var DefaultUIFont = sync.OnceValue(func() string {
	for _, face := range []struct{ family, file string }{
		{"FreeFolio Digits", "GoogleSansCode"},
		{"FreeFolio Latin", "GoogleSans"},
		{"FreeFolio CJK", "NotoSansSC"},
	} {
		for _, weight := range []string{"Regular", "Medium", "SemiBold"} {
			data, err := interfaceFonts.ReadFile("fonts/" + face.file + "-" + weight + ".ttf")
			if err != nil {
				panic(err)
			}
			if err := ui.RegisterFont(data, face.family); err != nil {
				panic(err)
			}
		}
	}
	return "FreeFolio Digits, FreeFolio Latin, FreeFolio CJK, system-ui"
})
