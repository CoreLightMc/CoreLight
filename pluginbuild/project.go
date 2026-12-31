package pluginbuild

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"

	"corelight/pluginapi"
	"corelight/pluginhost"
	"corelight/sdk"
)

var projectFile = map[string]string{"go": "go.mod", "rust": "Cargo.toml"}

// addProject puts what a compiler needs next to the code: the SDK, and the file that says where it is.
func addProject(dir, name, language string) error {
	files, from := map[string]string{}, language
	if language == "go" {
		files["go.mod"] = "module " + strings.ToLower(name) + "\n\ngo 1.24\n\nrequire corelight/sdk/go v1.0.0\n\nreplace corelight/sdk/go => ./sdk\n"
		files["sdk/go.mod"] = "module corelight/sdk/go\n\ngo 1.24\n"
	} else {
		files["Cargo.toml"] = fmt.Sprintf(`[package]
name = %q
version = "0.1.0"
edition = "2021"

[lib]
crate-type = ["cdylib"]

[dependencies]
corelight = { path = "sdk" }

[profile.release]
opt-level = 3
lto = true
panic = "abort"
strip = "debuginfo"
`, strings.ToLower(name))
	}
	for at, text := range files {
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(at)), []byte(text)); err != nil {
			return err
		}
	}
	return fs.WalkDir(sdk.Files, from, func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := sdk.Files.ReadFile(at)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(dir, "sdk", filepath.FromSlash(strings.TrimPrefix(at, from+"/"))), b)
	})
}

const goCode = `package main

import corelight "corelight/sdk/go"

func init() { corelight.Register(corelight.Plugin{Enable: enable}) }

func main() {}

// enable starts the plugin.
func enable() error {
	corelight.OnPlayerJoin(func(e *corelight.PlayerJoinEvent) {
		e.Player.Message("Hello, " + e.Player.Name() + "!")
	})
	hello := corelight.Command{Name: "hello", Description: "Says hello"}
	corelight.Server.AddCommand(hello, func(sender corelight.Sender, args []string) error {
		sender.Message("Hello from NAME!")
		return nil
	})
	return nil
}
`

const rustCode = `use corelight::*;

struct Plugin;

impl corelight::Plugin for Plugin {
    /// Starts the plugin.
    fn enable(&self) -> Result {
        on_player_join(|e| e.player.message(&format!("Hello, {}!", e.player.name()?)))?;
        let hello = Command { name: "hello".into(), description: "Says hello".into(), ..Default::default() };
        Server::add_command(&hello, |sender, _args| sender.message("Hello from NAME!"))
    }
}

corelight::plugin!(Plugin);
`

// New makes a project for a plugin in a new folder.
func New(dir, name, language string) error {
	manifest := fmt.Sprintf("name: %s\nversion: 0.1.0\napi: %q\nbuild: %s\n", name, pluginhost.APIVersion, language)
	if _, err := pluginapi.ParseManifest([]byte(manifest)); err != nil {
		return err
	}
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s exists already", dir)
	}
	file, code := "main.go", goCode
	if language == "rust" {
		file, code = "src/lib.rs", rustCode
	}
	if err := errors.Join(
		writeFile(filepath.Join(dir, pluginapi.ManifestFile), []byte(manifest)),
		writeFile(filepath.Join(dir, filepath.FromSlash(file)), []byte(strings.ReplaceAll(code, "NAME", name))),
		writeFile(filepath.Join(dir, ".gitignore"), []byte("/target/\n/"+pluginapi.ModuleFile+"\n")),
	); err != nil {
		return err
	}
	return addProject(dir, name, language)
}

const usage = `Tools for plugins:

  corelight plugin new go <name>     makes a project for a plugin in Go
  corelight plugin new rust <name>   makes a project for a plugin in Rust
  corelight plugin build [folder]    builds a plugin
  corelight plugin check <file>      tells whether this server can run a .wasm file
`

// Command does what someone has written after "corelight plugin", and returns the exit code.
func Command(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	switch {
	case len(args) == 3 && args[0] == "new" && projectFile[args[1]] != "":
		if err = New(args[2], filepath.Base(args[2]), args[1]); err == nil {
			fmt.Printf("%s is ready. Build it with: corelight plugin build %s\n", args[2], args[2])
		}
	case len(args) >= 1 && len(args) <= 2 && args[0] == "build":
		dir := "."
		if len(args) == 2 {
			dir = args[1]
		}
		var out string
		if out, err = Build(ctx, dir, Options{}); err == nil {
			fmt.Println("built", out)
		}
	case len(args) == 2 && args[0] == "check":
		var b []byte
		if b, err = os.ReadFile(args[1]); err == nil {
			if err = Check(b); err == nil {
				fmt.Println(path.Base(filepath.ToSlash(args[1])), "can run on this server, which has version", pluginhost.APIVersion, "of the plugin API")
			}
		}
	default:
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
