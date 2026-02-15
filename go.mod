module ytstt

go 1.24.0

require (
	github.com/lxn/walk v0.0.0-20210112085537-c389da54e794
	github.com/lxn/win v0.0.0-20210218163916-a377121e959e
	github.com/zalando/go-keyring v0.2.6
)

replace github.com/lxn/walk => ./third_party/walk

require (
	al.essio.dev/pkg/shellescape v1.5.1 // indirect
	github.com/danieljoos/wincred v1.2.2 // indirect
	github.com/godbus/dbus/v5 v5.1.0 // indirect
	golang.org/x/sys v0.41.0 // indirect
	gopkg.in/Knetic/govaluate.v3 v3.0.0 // indirect
)
