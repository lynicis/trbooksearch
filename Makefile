PHONY: sec vuln test

sec:
	go tool gosec -exclude-dir=.agents ./...

vuln:
	go tool govulncheck ./...

test:
	go test -race ./...
