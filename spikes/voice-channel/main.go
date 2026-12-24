package main

// The spike CLI: run one voice turn end to end and report the observable
// outcome. Exit codes: 0 ok, 1 local/upstream failure (honest message
// naming the component), 2 a guard deny blocked an induced command.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	var (
		input        = flag.String("input", "", "wav capture path (wav-file capture adapter)")
		url          = flag.String("url", DefaultURL, "omlx audio-runtime base URL")
		repo         = flag.String("repo", ".", "working repo the faust guard judges against")
		faustBin     = flag.String("faust-bin", "", "jai_faust binary path (empty = PATH)")
		confirm      = flag.Bool("confirm", false, "confirm-first: execute the induced command after the guard allows it")
		captureName  = flag.String("capture", DefaultCaptureName, "declared capture adapter name")
		sttName      = flag.String("stt", DefaultSTTName, "declared STT adapter name")
		brainName    = flag.String("brain", DefaultBrainName, "declared brain adapter name")
		ttsName      = flag.String("tts", DefaultTTSName, "declared TTS adapter name")
		playerName   = flag.String("player", DefaultPlayerName, "declared player adapter name (afplay|null)")
		bargeInAfter = flag.Duration("barge-in-after", 0, "barge-in trigger: interrupt playback this long after it starts")
		induce       = flag.String("induce", "", "guard probe: induce this command line as argv (space-separated), overriding the brain")
		timeout      = flag.Duration("timeout", 180*time.Second, "overall run timeout")
		measure      = flag.Bool("measure", false, "print the latency breakdown and first_word_ms")
		asJSON       = flag.Bool("json", false, "print the result as JSON")
	)
	flag.Parse()

	cfg := Config{
		Capture:      *captureName,
		STT:          *sttName,
		Brain:        *brainName,
		TTS:          *ttsName,
		Player:       *playerName,
		URL:          *url,
		Repo:         *repo,
		FaustBin:     *faustBin,
		Confirm:      *confirm,
		Input:        *input,
		BargeInAfter: *bargeInAfter,
	}
	if *induce != "" {
		cfg.Induce = strings.Fields(*induce)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	res, err := Run(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "voice-channel: %v\n", err)
		os.Exit(exitCode(res, err))
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		fmt.Print(renderResult(res))
	}
	if *measure {
		fmt.Printf("first_word_ms=%.1f\n", res.Timings.FirstWordMS)
	}
	os.Exit(exitCode(res, nil))
}
