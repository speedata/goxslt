module github.com/speedata/goxslt

go 1.25.0

require (
	github.com/speedata/goxml v1.0.14
	github.com/speedata/goxpath v1.0.26
	github.com/speedata/optionparser v1.2.1
)

require (
	golang.org/x/net v0.57.0 // indirect
	golang.org/x/text v0.40.0 // indirect
)

replace github.com/speedata/goxpath => ../goxpath

replace github.com/speedata/goxml => ../goxml
