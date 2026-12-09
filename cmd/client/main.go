package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/denisuvarov/openwrt-clipboard/internal/client"
)

var (
	serverURL = flag.String("server", "", "Server host:port or WebSocket URL (overrides config file)")
	clientID  = flag.String("id", "", "Client ID (auto-generated if empty)")
	debug     = flag.Bool("debug", false, "Enable debug logging (connection errors, reconnects, etc.)")
	version   = "dev" // Будет заменено при сборке через -ldflags
)

func main() {
	flag.Parse()

	// Адрес сервера: флаг > конфиг-файл > значение по умолчанию
	if *serverURL == "" {
		if url, ok := client.LoadServerURL(); ok {
			*serverURL = url
			if *debug {
				log.Printf("Using server URL from config file")
			}
		} else {
			*serverURL = client.DefaultServerURL
		}
	}

	log.Printf("OpenWRT Clipboard Client %s", version)

	address, err := client.ParseServerAddress(*serverURL)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Server URL: %s", address)
	session := client.StartSession(address, *clientID, *debug, false)
	sigint := make(chan os.Signal, 1)
	signal.Notify(sigint, os.Interrupt, syscall.SIGTERM)
	<-sigint
	session.Stop()
}
