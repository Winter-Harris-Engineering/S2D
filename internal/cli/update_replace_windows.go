//go:build windows

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// Windows locks a running executable. A detached PowerShell process waits for
// this CLI to exit, replaces it, and restores the previous file if the move
// fails. A failed replacement leaves the staged file for inspection.
func replaceCLI(target, staged string) (bool, error) {
	script, err := os.CreateTemp(filepath.Dir(target), ".s2d-update-*.ps1")
	if err != nil {
		return false, err
	}
	defer script.Close()
	content := `param([int]$ParentId, [string]$Target, [string]$Staged, [string]$ScriptPath)
$ErrorActionPreference = 'Stop'
$backup = "$Target.previous"
try {
  for ($i = 0; $i -lt 60; $i++) {
    if (-not (Get-Process -Id $ParentId -ErrorAction SilentlyContinue)) { break }
    Start-Sleep -Milliseconds 500
  }
  if (Get-Process -Id $ParentId -ErrorAction SilentlyContinue) { throw 's2d did not exit in time' }
  if (Test-Path -LiteralPath $backup) { Remove-Item -LiteralPath $backup -Force }
  Move-Item -LiteralPath $Target -Destination $backup -ErrorAction Stop
  try { Move-Item -LiteralPath $Staged -Destination $Target -ErrorAction Stop }
  catch {
    Move-Item -LiteralPath $backup -Destination $Target -ErrorAction Stop
    throw
  }
} catch {
  [Console]::Error.WriteLine("s2d update failed: $_; staged file: $Staged")
} finally {
  Remove-Item -LiteralPath $ScriptPath -Force -ErrorAction SilentlyContinue
}
`
	if _, err := script.WriteString(content); err != nil {
		return false, err
	}
	if err := script.Close(); err != nil {
		return false, err
	}
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script.Name(), "-ParentId", strconv.Itoa(os.Getpid()), "-Target", target, "-Staged", staged, "-ScriptPath", script.Name())
	if err := command.Start(); err != nil {
		return false, fmt.Errorf("start deferred updater: %w", err)
	}
	return true, nil
}
