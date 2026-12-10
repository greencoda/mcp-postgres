package main

import (
	"flag"

	mcp_app "github.com/greencoda/mcp-postgres/internal/app/mcp"
)

func main() {
	configFilePath := flag.String("c", "configs/mcp-config.yaml", "path to config file")
	flag.Parse()

	mcp_app.NewApp(configFilePath).Run()
}
