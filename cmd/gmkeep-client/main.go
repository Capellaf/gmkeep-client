// Command gmkeep-client is the GMKeep client for Windows. The GMKeep app
// opens it through a gmkeep://start?session=… link; it passively reads the
// Albion Online traffic, and when the reading stops it sends the batch to
// GMKeep. It only reads packets: it never sends, changes or injects anything
// in the game traffic.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/app"
)

// version is set at build time: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	baseURL := flag.String("base-url", api.DefaultBaseURL, "GMKeep app address")
	flag.Parse()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	os.Exit(app.Run(ctx, app.Options{
		Args:    flag.Args(),
		BaseURL: *baseURL,
		Version: version,
		UI:      app.NewUI(),
	}))
}
