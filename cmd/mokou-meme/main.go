// Command mokou-meme is a self-hosted reaction image finder.
//
//	mokou-meme init                 create mokou.toml and the folder layout
//	mokou-meme scrape               mirror a Danbooru pool or tag search
//	mokou-meme ai setup             pick a model, install/start llmster
//	mokou-meme tag                  AI-tag images that have no AI layer yet
//	mokou-meme embed                compute search vectors
//	mokou-meme serve                run the web UI
//	mokou-meme index                rescan, list or re-link orphaned metadata
//	mokou-meme search <query>       search from the terminal
//	mokou-meme healthcheck          exit 0 if the web UI answers (for Docker)
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata" // time zones work in minimal containers

	"golang.org/x/term"

	"mokou-meme/internal/ai"
	"mokou-meme/internal/config"
	"mokou-meme/internal/jobs"
	"mokou-meme/internal/library"
	"mokou-meme/internal/search"
	"mokou-meme/internal/web"
)

var version = "0.3.0"

const usage = `mokou-meme %s: a self-hosted reaction image finder

Usage: mokou-meme [--root DIR] <command> [flags]

Commands:
  init        create mokou.toml and the folder layout in --root
  scrape      download a Danbooru pool or search into the library
  ai setup    detect your hardware, choose a model, install/start llmster
              (add --lan so Docker or other machines can use the AI server)
  ai status   show whether the AI server answers
  tag         AI-tag images (only untagged ones unless told otherwise)
  embed       compute search vectors for semantic search
  serve       run the web UI
  index       rescan the library; list or re-link orphaned metadata
  search      search from the terminal
  healthcheck exit 0 if the web UI answers (used by Docker)
  version     print the version

--root defaults to $MOKOU_ROOT, else the current folder.
Run 'mokou-meme <command> -h' for a command's flags.
`

func main() {
	log.SetFlags(0)
	if err := dropPrivileges(); err != nil {
		log.Fatalf("error: %v", err)
	}
	root := os.Getenv("MOKOU_ROOT")
	if root == "" {
		root = "."
	}
	args := os.Args[1:]
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch {
		case args[0] == "--root" || args[0] == "-root":
			if len(args) < 2 {
				log.Fatal("--root needs a folder")
			}
			root, args = args[1], args[2:]
		case strings.HasPrefix(args[0], "--root="):
			root, args = strings.TrimPrefix(args[0], "--root="), args[1:]
		case args[0] == "-h" || args[0] == "--help":
			fmt.Printf(usage, version)
			return
		default:
			log.Fatalf("unknown flag %s", args[0])
		}
	}
	if len(args) == 0 {
		fmt.Printf(usage, version)
		os.Exit(2)
	}
	cmd, rest := args[0], args[1:]
	jobs.Prog = prog()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "init":
		err = cmdInit(root, rest)
	case "scrape":
		err = cmdScrape(ctx, root, rest)
	case "ai":
		err = cmdAI(ctx, root, rest)
	case "tag":
		err = cmdTag(ctx, root, rest)
	case "embed":
		err = cmdEmbed(ctx, root, rest)
	case "serve":
		err = cmdServe(ctx, root, rest)
	case "index":
		err = cmdIndex(root, rest)
	case "search":
		err = cmdSearch(ctx, root, rest)
	case "healthcheck":
		err = cmdHealthcheck(root)
	case "version":
		fmt.Println("mokou-meme", version)
	case "help":
		fmt.Printf(usage, version)
	default:
		fmt.Printf(usage, version)
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			log.Fatal("stopped")
		}
		log.Fatalf("error: %v", err)
	}
}

func open(root string) (*library.Library, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(cfg.Root, config.FileName)); err != nil {
		if os.Getenv("MOKOU_AUTOINIT") == "1" {
			// The Docker image sets MOKOU_AUTOINIT so a fresh /data volume just works.
			if err := os.MkdirAll(cfg.Root, 0o755); err != nil {
				return nil, err
			}
			if _, err := config.WriteDefault(cfg.Root, cfg.Danbooru.UserID); err != nil {
				return nil, fmt.Errorf("creating %s: %w (is the data folder writable by this user?)", config.FileName, err)
			}
			log.Printf("Created %s in %s with default settings.", config.FileName, cfg.Root)
			if cfg, err = config.Load(root); err != nil {
				return nil, err
			}
		} else {
			log.Printf("No %s in %s; using defaults. Run '%s init' to create one.", config.FileName, cfg.Root, prog())
		}
	}
	return library.Open(cfg)
}

// ---- console progress ----

type console struct {
	last time.Time
	tty  bool
}

func newConsole() *console {
	fi, _ := os.Stderr.Stat()
	return &console{tty: fi != nil && fi.Mode()&os.ModeCharDevice != 0}
}

func (c *console) Progress(done, total int, msg string) {
	if time.Since(c.last) < 200*time.Millisecond && done != total {
		return
	}
	c.last = time.Now()
	line := msg
	if total > 0 {
		line = fmt.Sprintf("[%d/%d] %s", done, total, msg)
	}
	if c.tty {
		if len(line) > 100 {
			line = line[:100]
		}
		fmt.Fprintf(os.Stderr, "\r\033[K%s", line)
		if done == total {
			fmt.Fprintln(os.Stderr)
		}
	} else if done == total || done%25 == 0 {
		fmt.Fprintln(os.Stderr, line)
	}
}

func (c *console) Summary(string) {}

func (c *console) Logf(format string, args ...any) {
	if c.tty {
		fmt.Fprint(os.Stderr, "\r\033[K")
	}
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// ---- commands ----

func cmdInit(root string, args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	userID := fs.Int("danbooru-user-id", 0, "your Danbooru user ID, for the User-Agent")
	fs.Parse(args)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	wrote, err := config.WriteDefault(root, *userID)
	if err != nil {
		return err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	if wrote {
		fmt.Printf("Created %s/%s and the folder layout.\n", cfg.Root, config.FileName)
	} else {
		fmt.Printf("%s/%s already exists; folders checked.\n", cfg.Root, config.FileName)
	}
	p := prog()
	fmt.Printf("Next:\n  %s scrape          # download pool 11667 (about 20-40 minutes at 1 request/s)\n  %s serve           # open http://127.0.0.1:8017/\n  %s ai setup        # optional: AI tags and meaning search\n", p, p, p)
	return nil
}

func cmdScrape(ctx context.Context, root string, args []string) error {
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	fs := flag.NewFlagSet("scrape", flag.ExitOnError)
	pool := fs.Int("pool", lib.Cfg.Danbooru.DefaultPool, "pool ID (0 to use --tags only)")
	tags := fs.String("tags", "", "Danbooru tag search (added to the pool, or used alone with --pool 0)")
	full := fs.Bool("full", false, "re-fetch notes for every post, not just changed ones")
	dry := fs.Bool("dry-run", false, "read metadata only; download and write nothing")
	fs.Parse(args)
	return jobs.Scrape(ctx, lib, jobs.ScrapeOptions{Pool: *pool, Tags: *tags, Full: *full, DryRun: *dry}, newConsole())
}

func cmdTag(ctx context.Context, root string, args []string) error {
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	fs := flag.NewFlagSet("tag", flag.ExitOnError)
	where := fs.String("where", "", `only images matching this search, e.g. "in:_inbox"`)
	force := fs.Bool("force", false, "re-tag images that already have AI tags")
	changed := fs.Bool("prompt-changed", false, "also re-tag images tagged with an older prompt version")
	limit := fs.Int("limit", 0, "stop after this many images (0 = no limit)")
	noEmbed := fs.Bool("no-embed", false, "skip computing search vectors afterwards")
	fs.Parse(args)
	if _, err := jobs.CheckServer(ctx, lib); err != nil {
		if ok := offerSetup(ctx, root, lib.Cfg); !ok {
			return err
		}
	}
	return jobs.Tag(ctx, lib, jobs.TagOptions{Where: *where, Force: *force, PromptChanged: *changed, Limit: *limit, NoEmbed: *noEmbed}, newConsole())
}

func cmdEmbed(ctx context.Context, root string, args []string) error {
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	fs := flag.NewFlagSet("embed", flag.ExitOnError)
	force := fs.Bool("force", false, "recompute every vector")
	fs.Parse(args)
	return jobs.Embed(ctx, lib, *force, newConsole())
}

func cmdServe(ctx context.Context, root string, args []string) error {
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", lib.Cfg.Server.Listen, `address to listen on ("0.0.0.0:8017" for your LAN)`)
	useTLS := fs.Bool("tls", lib.Cfg.Server.TLS, "serve HTTPS with a private certificate authority (needed for copy on other devices)")
	fs.Parse(args)
	srv, err := web.New(lib)
	if err != nil {
		return err
	}
	log.Printf("Loaded %d images (%d with search vectors).", lib.Count(), lib.VectorCount())
	return srv.Run(ctx, *listen, *useTLS)
}

func cmdIndex(root string, args []string) error {
	fs := flag.NewFlagSet("index", flag.ExitOnError)
	orphans := fs.Bool("orphans", false, "list metadata folders whose image is missing")
	relink := fs.Bool("relink", false, "re-attach orphaned Danbooru metadata to files named danbooru-<post>.*")
	rebuild := fs.Bool("rebuild", false, "delete the cache database first (vectors are kept only if you re-run embed)")
	fs.Parse(args)
	if *rebuild {
		cfg, err := config.Load(root)
		if err != nil {
			return err
		}
		for _, f := range []string{"mokou.db", "mokou.db-wal", "mokou.db-shm"} {
			os.Remove(cfg.CacheDir() + "/" + f)
		}
		fmt.Println("Cache deleted; rebuilding.")
	}
	start := time.Now()
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	fmt.Printf("Indexed %d images in %s; %d with search vectors.\n", lib.Count(), time.Since(start).Round(time.Millisecond), lib.VectorCount())
	o := lib.Orphans()
	if len(o) > 0 {
		fmt.Printf("%d metadata folders have no image in the library.\n", len(o))
	}
	if *orphans {
		for _, h := range o {
			src, _ := lib.Store.ReadSource(h)
			desc := ""
			if src != nil {
				desc = fmt.Sprintf("danbooru post %d", src.PostID)
			}
			fmt.Printf("  %s %s\n", h, desc)
		}
	}
	if *relink || len(o) > 0 {
		pairs, err := lib.RelinkOrphans(!*relink)
		if err != nil {
			return err
		}
		for _, p := range pairs {
			verb := "would re-link"
			if *relink {
				verb = "re-linked"
			}
			fmt.Printf("  %s %s -> %s\n", verb, p[0], p[1])
		}
		if !*relink && len(pairs) > 0 {
			fmt.Printf("Run '%s index --relink' to apply.\n", prog())
		}
	}
	return nil
}

func cmdSearch(ctx context.Context, root string, args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	mode := fs.String("mode", "fuzzy", "all | exact | fuzzy | semantic (all and semantic need the AI server)")
	sortBy := fs.String("sort", "", "relevance | newest | oldest | name | used | pool | random")
	n := fs.Int("n", 20, "results to show")
	fs.Parse(args)
	lib, err := open(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	if m := search.ParseMode(*mode); m == search.ModeAll || m == search.ModeSemantic {
		cfg := lib.Cfg
		cli := ai.NewClient(cfg.AI.BaseURL, cfg.AI.APIKey, 10*time.Second)
		lib.SetEmbedder(&ai.QueryEmbedder{Client: cli, Model: cfg.AI.EmbedModel, Prefix: cfg.AI.EmbedQueryPrefix, Dims: cfg.AI.EmbedDims})
		lib.Cfg.AI.SemanticTimeoutMs = 5000
	}
	start := time.Now()
	res := lib.Search(ctx, library.SearchRequest{Q: strings.Join(fs.Args(), " "), Mode: search.ParseMode(*mode), Sort: *sortBy, Limit: *n})
	fmt.Printf("%d results in %s (sorted by %s)\n", res.Total, time.Since(start).Round(time.Microsecond), res.SortedBy)
	if res.SemError != "" {
		fmt.Printf("(semantic search unavailable: %s)\n", res.SemError)
	}
	for _, m := range res.Memes {
		fmt.Printf("  %-40s  %s\n", m.Primary().Path, m.Caption())
	}
	return nil
}

func cmdHealthcheck(root string) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.Server.Listen)
	if err != nil {
		return fmt.Errorf("server.listen %q: %w", cfg.Server.Listen, err)
	}
	scheme := "http"
	if cfg.Server.TLS {
		scheme = "https"
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{
		// Only ever talks to itself on localhost, so the private certificate is fine.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	resp, err := client.Get(fmt.Sprintf("%s://127.0.0.1:%s/healthz", scheme, port))
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("health check: HTTP %d", resp.StatusCode)
	}
	return nil
}

// inContainer reports whether mokou-meme runs inside Docker.
func inContainer() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil || os.Getenv("MOKOU_IN_DOCKER") == "1"
}

// ---- AI setup ----

func cmdAI(ctx context.Context, root string, args []string) error {
	if len(args) == 0 || (args[0] != "setup" && args[0] != "status") {
		return errors.New("usage: mokou-meme ai setup [--lan] | mokou-meme ai status")
	}
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	if args[0] == "setup" && inContainer() {
		fmt.Printf(`'ai setup' installs and starts LM Studio, which does not run inside this container.

Run the AI on a machine with a GPU instead (it can be the Docker host):
  1. Install LM Studio or llmster there and download %s and %s.
  2. Start its server for the network:  lms server start --port 1234 --bind 0.0.0.0
  3. Set MOKOU_AI_BASE_URL in your .env file, for example
       MOKOU_AI_BASE_URL=http://host.docker.internal:1234/v1   (AI on the Docker host)
       MOKOU_AI_BASE_URL=http://192.168.1.20:1234/v1           (AI on another PC)
  4. Restart:  docker compose up -d
Then check it with:  docker compose exec mokou-meme mokou-meme ai status
`, cfg.AI.ChatModel, cfg.AI.EmbedModel)
		return nil
	}
	if args[0] == "status" {
		cli := ai.NewClient(cfg.AI.BaseURL, cfg.AI.APIKey, 5*time.Second)
		ids, err := cli.Models(ctx)
		if err != nil {
			fmt.Printf("AI server at %s is not answering: %v\n", cfg.AI.BaseURL, err)
			return nil
		}
		fmt.Printf("AI server at %s offers: %s\n", cfg.AI.BaseURL, strings.Join(ids, ", "))
		for _, want := range []string{cfg.AI.ChatModel, cfg.AI.EmbedModel} {
			if !contains(ids, want) {
				fmt.Printf("  note: %s is not loaded\n", want)
			}
		}
		return nil
	}
	fs := flag.NewFlagSet("ai setup", flag.ExitOnError)
	lan := fs.Bool("lan", false, "let other machines and Docker containers use this AI server (binds it to 0.0.0.0)")
	fs.Parse(args[1:])
	aiLAN = *lan
	return aiSetup(ctx, root, cfg)
}

// aiLAN makes 'ai setup' start the AI server for the whole network.
var aiLAN bool

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var stdin = bufio.NewReader(os.Stdin)

func ask(prompt, def string) string {
	fmt.Print(prompt)
	if def != "" {
		fmt.Printf(" [%s]", def)
	}
	fmt.Print(": ")
	line, _ := stdin.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func yes(prompt string, def bool) bool {
	d := "y/N"
	if def {
		d = "Y/n"
	}
	a := strings.ToLower(ask(prompt+" ("+d+")", ""))
	if a == "" {
		return def
	}
	return a == "y" || a == "yes"
}

// interactive is true when a person can answer questions on this terminal.
func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// offerSetup runs setup when the AI server is down and someone is at the terminal.
func offerSetup(ctx context.Context, root string, cfg *config.Config) bool {
	if !interactive() || inContainer() {
		return false
	}
	fmt.Printf("The AI server at %s is not answering.\n", cfg.AI.BaseURL)
	if !yes("Run AI setup now", true) {
		return false
	}
	if err := aiSetup(ctx, root, cfg); err != nil {
		fmt.Println("Setup failed:", err)
		return false
	}
	return true
}

func aiSetup(ctx context.Context, root string, cfg *config.Config) error {
	if !interactive() {
		return errors.New("ai setup asks questions; run it in a terminal")
	}
	fmt.Println("Detecting hardware…")
	hw := ai.DetectHardware(ctx)
	fmt.Printf("  %s\n", hw)
	rec := ai.Recommend(hw)
	fmt.Println("\nChat models (memory is approximate, for 4-bit weights):")
	def := 1
	for i, m := range ai.ChatModels {
		mark := " "
		if m.Key == rec.Key {
			mark = "*"
			def = i + 1
		}
		fits := ""
		if hw.UsableGB() > 0 && m.MinGB > hw.UsableGB() {
			fits = "  (likely too big for this machine)"
		}
		fmt.Printf(" %s %d. %-24s ~%2.0f GB  %s%s\n", mark, i+1, m.Name, m.MinGB, m.Summary, fits)
	}
	if cur := cfg.AI.ChatModel; cur != "" {
		fmt.Printf("Currently configured: %s\n", cur)
	}
	choice := ask("\nPick a model (1-5) or type any LM Studio model key", strconv.Itoa(def))
	model := choice
	if n, err := strconv.Atoi(choice); err == nil && n >= 1 && n <= len(ai.ChatModels) {
		model = ai.ChatModels[n-1].Key
	}
	embed := cfg.AI.EmbedModel
	if embed == "" {
		embed = ai.EmbedModelKey
	}
	if _, err := os.Stat(cfg.Root + "/" + config.FileName); err == nil {
		if err := config.SetValue(cfg.Root, "ai", "chat_model", strconv.Quote(model)); err != nil {
			return err
		}
		if err := config.SetValue(cfg.Root, "ai", "embed_model", strconv.Quote(embed)); err != nil {
			return err
		}
		fmt.Printf("Saved chat_model = %q and embed_model = %q in mokou.toml.\n", model, embed)
	} else if !aiLAN {
		fmt.Printf("No mokou.toml yet; run '%s init' and set chat_model = %q.\n", prog(), model)
	}
	cfg.AI.ChatModel, cfg.AI.EmbedModel = model, embed

	lms := ai.FindLMS()
	if lms == "" {
		fmt.Println("\nNeither llmster nor LM Studio is installed.")
		name, a := ai.InstallCommand()
		fmt.Printf("The official installer is:\n  %s %s\n", name, strings.Join(a, " "))
		if !yes("Install llmster now", true) {
			fmt.Println("Skipped. Any OpenAI-compatible server works too: set [ai] base_url in mokou.toml.")
			return nil
		}
		if err := ai.Interactive(name, a...); err != nil {
			return fmt.Errorf("installer failed: %w", err)
		}
		if lms = ai.FindLMS(); lms == "" {
			return fmt.Errorf("installed, but 'lms' was not found; open a new terminal (so PATH updates) and run '%s ai setup' again", prog())
		}
	} else {
		fmt.Printf("\nFound lms at %s\n", lms)
	}
	port := 1234
	if i := strings.LastIndex(cfg.AI.BaseURL, ":"); i >= 0 {
		p := strings.TrimSuffix(cfg.AI.BaseURL[i+1:], "/v1")
		if n, err := strconv.Atoi(strings.Trim(p, "/")); err == nil {
			port = n
		}
	}
	if !yes(fmt.Sprintf("Download (if needed) and load %s and %s, and start the server on port %d", model, embed, port), true) {
		return nil
	}
	return startModels(ctx, lms, cfg, model, embed, port)
}

func serverStartArgs(port int) []string {
	args := []string{"server", "start", "--port", strconv.Itoa(port)}
	if aiLAN {
		args = append(args, "--bind", "0.0.0.0")
	}
	return args
}

func gb(b int64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

// startModels downloads, loads and checks the models, explaining any failure.
func startModels(ctx context.Context, lms string, cfg *config.Config, model, embed string, port int) error {
	for _, step := range [][]string{
		{"daemon", "up"},
		{"get", model, "--yes"},
		{"get", embed, "--yes"},
		serverStartArgs(port),
	} {
		if err := ai.LMS(lms, step...); err != nil && step[0] != "daemon" {
			return fmt.Errorf("lms %s failed: %w", strings.Join(step, " "), err)
		}
	}

	loaded, err := ai.Loaded(lms)
	if err != nil {
		fmt.Printf("(could not list loaded models: %v)\n", err)
	}
	chatLoaded, embedLoaded := false, false
	var others []ai.LoadedModel
	for _, l := range loaded {
		switch {
		case l.Identifier == model:
			chatLoaded = true
		case l.Identifier == embed:
			embedLoaded = true
		case l.Type != "embedding":
			others = append(others, l)
		}
	}
	if len(others) > 0 && !chatLoaded {
		fmt.Println("\nThese models are already loaded and use GPU memory:")
		for _, o := range others {
			fmt.Printf("  %s (%s)\n", o.Identifier, gb(o.SizeBytes))
		}
		if yes(fmt.Sprintf("Unload them so %s fits", model), true) {
			for _, o := range others {
				if err := ai.LMS(lms, "unload", o.Identifier); err != nil {
					fmt.Printf("  could not unload %s: %v\n", o.Identifier, err)
				}
			}
		}
	}

	if chatLoaded {
		fmt.Printf("\n%s is already loaded.\n", model)
	} else if err := ai.LMS(lms, ai.LoadArgs(model, cfg.AI.ContextLength, "max", false)...); err != nil {
		fmt.Printf("\nLM Studio could not load %s fully onto the GPU.\n", model)
		fmt.Println("That usually means it does not fit in GPU memory next to everything else using it.")
		if !yes("Try again with about a fifth of it on the CPU? It works, but tagging is slower", true) {
			return fmt.Errorf("%s is not loaded. Pick a smaller model with '%s ai setup', or free GPU memory ('lms ps', 'lms unload --all')", model, prog())
		}
		if err := ai.LMS(lms, ai.LoadArgs(model, cfg.AI.ContextLength, "0.8", false)...); err != nil {
			return fmt.Errorf("%s still did not load. Free GPU memory ('lms ps', 'lms unload --all') or choose a smaller model with '%s ai setup'", model, prog())
		}
	}
	if embedLoaded {
		fmt.Printf("%s is already loaded.\n", embed)
	} else if err := ai.LMS(lms, ai.LoadArgs(embed, 0, "", true)...); err != nil {
		fmt.Printf("(the embedding model did not load: %v; meaning search will be unavailable)\n", err)
	}

	fmt.Printf("\nChecking that %s answers…\n", model)
	t := &ai.Tagger{Client: ai.NewClient(cfg.AI.BaseURL, cfg.AI.APIKey, 3*time.Minute), Model: model}
	if err := t.Ping(ctx); err != nil {
		return jobs.ModelError(model, err)
	}
	if aiLAN {
		fmt.Printf("\nReady. The AI server accepts connections from your network on port %d.\n", port)
		fmt.Printf("On the machine running mokou-meme (or in its Docker .env), set the AI address to:\n")
		fmt.Printf("  http://<this machine's LAN address>:%d/v1   (Docker on this same machine: http://host.docker.internal:%d/v1)\n", port, port)
		fmt.Printf("  and the model to: %s\n", model)
		return nil
	}
	fmt.Printf("\nReady. Now run:\n  %s tag\n", prog())
	return nil
}

// prog is how the user runs mokou-meme, for copy-pasteable advice.
func prog() string {
	if inContainer() {
		return "docker compose exec mokou-meme mokou-meme"
	}
	return os.Args[0]
}
