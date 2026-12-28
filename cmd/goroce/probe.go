package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/luscis/goroce/internal/probe"
)

func probePorts(fs *flag.FlagSet, args []string) error {
	count := fs.Int("count", 1, "Number of samples, 0 for continuous sampling")
	interval := fs.Duration("interval", time.Second, "Sampling interval, e.g. 500ms or 2s")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *count < 0 || *interval <= 0 {
		return fmt.Errorf("invalid sampling options")
	}
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	for i := 0; *count == 0 || i < *count; i++ {
		if i > 0 {
			<-tick.C
		}
		s, err := probe.Collect("/sys")
		if err != nil {
			return err
		}
		if err = json.NewEncoder(os.Stdout).Encode(s); err != nil {
			return err
		}
	}
	return nil
}
