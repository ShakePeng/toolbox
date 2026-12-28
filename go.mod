module toolbox

go 1.27.3

tool github.com/egoist/mygo/cmd/mygo

require (
	github.com/ShakePeng/toolbox-plugins/sdk v0.1.0
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.8.3
	github.com/fsnotify/fsnotify v1.9.0
	github.com/mozillazg/go-pinyin v0.21.0
	golang.org/x/sys v0.48.0
	golang.org/x/text v0.43.0
)

require (
	github.com/gen2brain/webp v0.6.4 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/net v0.59.0 // indirect
)

replace github.com/ShakePeng/toolbox-plugins/sdk => ./sdk
