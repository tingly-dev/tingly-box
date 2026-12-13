//go:build unix

package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/tingly-dev/tingly-box/infer"
)

func init() { watchReload = watchDirectory }

func watchDirectory(models *infer.Directory) func() {
	changes := make(chan os.Signal, 1)
	signal.Notify(changes, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range changes {
			if err := models.Reload(); err != nil {
				log.Printf("tingly-infer reload rejected, keeping current models: %v", err)
				continue
			}
			log.Printf("tingly-infer reloaded %v", models.IDs())
		}
	}()
	return func() { signal.Stop(changes); close(changes); <-done }
}
