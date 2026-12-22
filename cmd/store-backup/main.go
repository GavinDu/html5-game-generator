// Command store-backup creates or restores a checksummed snapshot of the
// file-backed game store, or runs a restore drill. Run backup and restore
// with the same state path configured for the service; stop writes to the
// service during restore.
//
//	store-backup -mode backup  -state telemetry/store-state.json -backup /backups/store.json
//	store-backup -mode restore -state telemetry/store-state.json -backup /backups/store.json
//	store-backup -mode drill   -backup /backups/store.json [-work /tmp/drill]
//
// A drill restores the backup into an empty directory, restarts from the
// restored file, serves it on a private loopback server and checks every
// published game's package and assets. It prints a JSON report and exits
// 1 when the drill finds a problem. It never touches the live snapshot.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"doodlequest/internal/restoredrill"
	"doodlequest/internal/store"
)

func main() {
	mode := flag.String("mode", "", "operation: backup, restore or drill")
	statePath := flag.String("state", "", "live store snapshot path (backup and restore)")
	backupPath := flag.String("backup", "", "backup file path")
	workDir := flag.String("work", "", "empty directory for a drill (default: a new temporary directory)")
	flag.Parse()
	if *mode == "drill" {
		drill(*backupPath, *workDir)
		return
	}
	if *statePath == "" || *backupPath == "" || *statePath == *backupPath {
		fail("both -state and -backup are required and must differ")
	}
	st := store.NewMemoryStore()
	if err := st.EnablePersistence(*statePath); err != nil && *mode != "restore" {
		fail("load store: %v", err)
	}
	switch *mode {
	case "backup":
		if err := st.BackupTo(*backupPath); err != nil {
			fail("backup failed: %v", err)
		}
		fmt.Println("backup created and checksummed")
	case "restore":
		if err := st.RestoreFrom(*backupPath); err != nil {
			fail("restore failed: %v", err)
		}
		fmt.Println("backup validated and restored atomically")
	default:
		fail("-mode must be backup, restore or drill")
	}
}

func drill(backupPath, workDir string) {
	if backupPath == "" {
		fail("-backup is required for a drill")
	}
	if workDir == "" {
		dir, err := os.MkdirTemp("", "store-restore-drill-")
		if err != nil {
			fail("create work directory: %v", err)
		}
		workDir = dir
	}
	rep, err := restoredrill.Run(backupPath, workDir)
	if err != nil {
		fail("drill could not run: %v", err)
	}
	out, _ := json.MarshalIndent(struct {
		WorkDir string `json:"work_dir"`
		*restoredrill.Report
	}{workDir, rep}, "", "  ")
	fmt.Println(string(out))
	if !rep.Passed {
		os.Exit(1)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
