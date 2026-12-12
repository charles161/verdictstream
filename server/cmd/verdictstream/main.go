package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/charles161/verdictstream/server/internal/api"
	"github.com/charles161/verdictstream/server/internal/corpus"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "HTTP listen address")
	pages := flag.Int("pages", 500, "Number of pages in generated evidence corpus")
	corpusDir := flag.String("corpus", "./corpus", "Directory containing case_500p.pdf")
	staticDir := flag.String("static", "./web/dist", "Directory containing built Vite frontend")
	flag.Parse()

	start := time.Now()
	c := corpus.GenerateCorpus(*pages)

	pdfPath := filepath.Join(*corpusDir, fmt.Sprintf("case_%dp.pdf", *pages))
	if _, err := os.Stat(pdfPath); os.IsNotExist(err) {
		if err := os.MkdirAll(*corpusDir, 0o755); err == nil {
			if f, err := os.Create(pdfPath); err == nil {
				_ = corpus.WritePDF(f, c)
				_ = f.Close()
			}
		}
	}

	resolvedStatic := *staticDir
	if _, err := os.Stat(resolvedStatic); os.IsNotExist(err) {
		resolvedStatic = ""
	}

	srv, err := api.NewServer(api.Config{
		Corpus:    c,
		PDFPath:   pdfPath,
		StaticDir: resolvedStatic,
	})
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("VerdictStream listening on http://%s (%d pages, %d clauses, boot=%s, static=%q)",
			*addr, len(c.Pages), len(c.Clauses), time.Since(start).Round(time.Millisecond), resolvedStatic)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}
