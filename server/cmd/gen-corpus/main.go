package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/charles161/verdictstream/server/internal/corpus"
)

func main() {
	outDir := flag.String("out", "../corpus", "output directory for generated PDF and corpus metadata")
	pages := flag.Int("pages", 500, "number of pages to generate")
	flag.Parse()

	start := time.Now()
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir %s: %v\n", *outDir, err)
		os.Exit(1)
	}

	c := corpus.GenerateCorpus(*pages)

	pdfPath := filepath.Join(*outDir, fmt.Sprintf("case_%dp.pdf", *pages))
	f, err := os.Create(pdfPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create pdf: %v\n", err)
		os.Exit(1)
	}
	if err := corpus.WritePDF(f, c); err != nil {
		_ = f.Close()
		fmt.Fprintf(os.Stderr, "write pdf: %v\n", err)
		os.Exit(1)
	}
	if err := f.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close pdf: %v\n", err)
		os.Exit(1)
	}

	clausesPath := filepath.Join(*outDir, "clauses.json")
	if err := writeJSON(clausesPath, c.Clauses); err != nil {
		fmt.Fprintf(os.Stderr, "write clauses.json: %v\n", err)
		os.Exit(1)
	}

	manifestPath := filepath.Join(*outDir, "manifest.json")
	if err := writeJSON(manifestPath, c.BuildManifest()); err != nil {
		fmt.Fprintf(os.Stderr, "write manifest.json: %v\n", err)
		os.Exit(1)
	}

	fi, _ := os.Stat(pdfPath)
	fmt.Printf("Generated %d-page corpus in %s:\n  PDF:      %s (%d bytes)\n  Clauses:  %d (%s)\n  Manifest: %s\n",
		len(c.Pages), time.Since(start).Round(time.Millisecond), pdfPath, fi.Size(), len(c.Clauses), clausesPath, manifestPath)
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
