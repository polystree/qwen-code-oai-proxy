// qwen-proxy is a single binary that serves as an OpenAI-compatible proxy
// for the Qwen API, with built-in account management and credential migration.
//
// Usage:
//
//	qwen-proxy [command]
//
// Commands:
//
//	serve (default)    Start the proxy server
//	auth               Manage Qwen accounts (add, list, clear, remove, counts)
//	migrate            Import legacy ~/.qwen/oauth_creds*.json files into the database
//
// Run "qwen-proxy <command> --help" for more information on a command.
package main

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

var version = "dev"

func main() {
	// Load .env file if present (before any config.Load calls).
	_ = godotenv.Load()

	cmd := "serve" //nolint:goconst // CLI default used contextually
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	switch cmd {
	case "serve":
		// Strip "serve" from args so flags work naturally
		if len(os.Args) > 1 && os.Args[1] == "serve" {
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
		runServe()
	case "auth":
		os.Args = append(os.Args[:1], os.Args[2:]...)
		runAuth()
	case "migrate":
		os.Args = append(os.Args[:1], os.Args[2:]...)
		runMigrate()
	case "version":
		fmt.Println("qwen-proxy", version)
	case "help", "--help", "-h":
		printUsage()
	default:
		// Default: start serve (backward compat with flags like --port)
		runServe()
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `qwen-proxy — OpenAI-compatible proxy for Qwen API

Usage:
  qwen-proxy [command] [flags]

Commands:
  serve              Start the proxy server (default)
  auth               Manage Qwen accounts
    auth add [id]      Add/re-auth an account (default ID: "default")
    auth list          List all accounts with status
    auth clear         Remove all accounts from DB and ~/.qwen/
    auth remove <id>   Remove a specific account
    auth counts        Show request counts per account
  migrate            Import ~/.qwen/oauth_creds*.json into the database
  version            Print version

Environment:
  See .env.example for all available configuration variables.
`)
}
