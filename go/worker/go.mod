module github.com/gugabfigueiredo/gg-stack/go/worker

go 1.26.1

require (
	github.com/gugabfigueiredo/gg-stack/go/api v0.0.0
	github.com/gugabfigueiredo/gg-stack/go/library/titlefetch v0.0.0
	github.com/stretchr/testify v1.11.1
)

require (
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/gugabfigueiredo/gg-stack/go/library/titlefetch => ../library/titlefetch

replace github.com/gugabfigueiredo/gg-stack/go/api => ../api
