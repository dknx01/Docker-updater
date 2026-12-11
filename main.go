package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type DockerOpts struct {
	Up   []string `json:"up"`
	Down []string `json:"down"`
}

type Entry struct {
	Folder string     `json:"folder"`
	Images []string   `json:"images"`
	Docker DockerOpts `json:"docker"` // optional
}

type Status int

const (
	StatusUpToDate Status = iota
	StatusUpdated
	StatusNew
	StatusFailed
)

type Result struct {
	Status Status
	Err    string
}

// imageID returns the local image ID, or an error if the image isn't present locally.
func imageID(image string) (string, error) {
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// pull pulls an image and compares the local image ID before and after.
func pull(image string) Result {
	before, beforeErr := imageID(image)

	out, err := exec.Command("docker", "pull", image).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if lines := strings.Split(msg, "\n"); len(lines) > 0 {
			msg = lines[len(lines)-1]
		}
		return Result{Status: StatusFailed, Err: msg}
	}

	after, err := imageID(image)
	if err != nil {
		return Result{Status: StatusFailed, Err: "image not found locally after pull: " + err.Error()}
	}

	switch {
	case beforeErr != nil:
		return Result{Status: StatusNew}
	case before != after:
		return Result{Status: StatusUpdated}
	default:
		return Result{Status: StatusUpToDate}
	}
}

// splitArgs splits a string into arguments, respecting single and double quotes.
func splitArgs(s string) []string {
	var args []string
	var cur strings.Builder
	var quote rune
	inArg := false

	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inArg = true
		case r == ' ' || r == '\t':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args
}

// flatten splits every string of the list into separate arguments.
func flatten(list []string) []string {
	var out []string
	for _, s := range list {
		out = append(out, splitArgs(s)...)
	}
	return out
}

// runCompose runs: docker compose <extra...> <action...> in the given folder.
func runCompose(folder string, extra []string, action ...string) error {
	args := []string{"compose"}
	args = append(args, extra...)
	args = append(args, action...)

	fmt.Printf("    $ docker %s\n", strings.Join(args, " "))

	cmd := exec.Command("docker", args...)
	cmd.Dir = folder
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func printList(title string, items []string) {
	fmt.Printf("%s (%d)\n", title, len(items))
	for _, it := range items {
		fmt.Printf("  - %s\n", it)
	}
}

func printEndCredit() {
	fmt.Fprintln(os.Stdout, "> Docker Updater by dknx01")
}

func main() {
	fmt.Fprintln(os.Stdout, "========================")
	fmt.Fprintln(os.Stdout, "| Docker update images |")
	fmt.Fprintln(os.Stdout, "========================")
	file := flag.String("f", "images.json", "path to the JSON config file")
	flag.Parse()

	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read %s: %v\n", *file, err)
		os.Exit(1)
	}

	var entries map[string]Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		fmt.Fprintf(os.Stderr, "invalid JSON in %s: %v\n", *file, err)
		os.Exit(1)
	}

	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)

	results := map[string]Result{} // image -> result (each image is pulled only once)
	var order []string             // unique images in processing order
	toRestart := map[string]bool{} // NAME -> needs restart

	for _, name := range names {
		entry := entries[name]
		for _, image := range entry.Images {
			res, seen := results[image]
			if !seen {
				fmt.Printf("==> %s\n", image)
				res = pull(image)
				results[image] = res
				order = append(order, image)

				switch res.Status {
				case StatusUpdated:
					fmt.Println("    updated")
				case StatusNew:
					fmt.Println("    newly pulled")
				case StatusUpToDate:
					fmt.Println("    up to date")
				case StatusFailed:
					fmt.Printf("    failed: %s\n", res.Err)
				}
			}
			if res.Status == StatusUpdated {
				toRestart[name] = true
			}
		}
	}

	var updated, newly, upToDate, failed []string
	for _, img := range order {
		r := results[img]
		switch r.Status {
		case StatusUpdated:
			updated = append(updated, img)
		case StatusNew:
			newly = append(newly, img)
		case StatusUpToDate:
			upToDate = append(upToDate, img)
		case StatusFailed:
			failed = append(failed, fmt.Sprintf("%s (%s)", img, r.Err))
		}
	}

	fmt.Println("\n================ Summary ================")
	printList("Updated", updated)
	printList("Newly pulled", newly)
	printList("Up to date", upToDate)
	printList("Failed", failed)

	if len(toRestart) == 0 {
		fmt.Println("\nNo restarts required.")
		printEndCredit()
		return
	}

	fmt.Println("\n================ Restart ================")
	var restartOK, restartFailed []string
	for _, name := range names {
		if !toRestart[name] {
			continue
		}
		entry := entries[name]
		fmt.Printf("==> %s (%s)\n", name, entry.Folder)

		downArgs := flatten(entry.Docker.Down)
		upArgs := flatten(entry.Docker.Up)

		if err := runCompose(entry.Folder, downArgs, "down"); err != nil {
			fmt.Printf("    docker compose down failed: %v\n", err)
			restartFailed = append(restartFailed, name)
			continue
		}
		if err := runCompose(entry.Folder, upArgs, "up", "-d"); err != nil {
			fmt.Printf("    docker compose up -d failed: %v\n", err)
			restartFailed = append(restartFailed, name)
			continue
		}
		restartOK = append(restartOK, name)
	}

	fmt.Println()
	printList("Restarted", restartOK)
	printList("Restart failed", restartFailed)

	printEndCredit()

	if len(failed) > 0 || len(restartFailed) > 0 {
		os.Exit(1)
	}
}
