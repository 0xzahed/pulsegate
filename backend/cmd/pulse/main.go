// Command pulse runs the PulseGate health-check engine.
package main

import (
	"pulsegate/internal/alert"
	"pulsegate/internal/app"
	"pulsegate/internal/pulse"
)

func main() {
	ctx, cancel, d := app.Start("pulse")
	defer cancel()
	if err := pulse.New(d.DB, d.RDB, d.Cfg, alert.FromEnv()).Run(ctx); err != nil {
		app.Fatal("pulse", err)
	}
}
