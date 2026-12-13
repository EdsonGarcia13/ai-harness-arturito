package main

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type pickPathInput struct {
	Title string `json:"title,omitempty"`
}

type pickPathResult struct {
	Path      string `json:"path,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

const winModernFolderPickerScript = `
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$code = @'
using System;
using System.Runtime.InteropServices;

public static class ArturitoFolderPicker {
    [ComImport, Guid("DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7")]
    private class FileOpenDialog {}

    [ComImport, Guid("42f85136-db7e-439c-85f1-e4075d135fc8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IFileOpenDialog {
        [PreserveSig] int Show(IntPtr parent);
        void SetFileTypes(); void SetFileTypeIndex(); void GetFileTypeIndex(); void Advise(); void Unadvise();
        void SetOptions(uint fos);
        void GetOptions(out uint fos);
        void SetDefaultFolder(); void SetFolder(); void GetFolder(); void GetCurrentSelection();
        void SetFileName(); void GetFileName();
        void SetTitle([MarshalAs(UnmanagedType.LPWStr)] string pszTitle);
        void SetOkButtonLabel(); void SetFileNameLabel();
        void GetResult(out IShellItem ppsi);
    }

    [ComImport, Guid("43826D1E-E718-42EE-BC55-A1E261C37BFE"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellItem {
        void BindToHandler(); void GetParent();
        void GetDisplayName(uint sigdnName, [MarshalAs(UnmanagedType.LPWStr)] out string ppszName);
    }

    public static string Pick(string title) {
        var dlg = (IFileOpenDialog)new FileOpenDialog();
        uint opts;
        dlg.GetOptions(out opts);
        dlg.SetOptions(opts | 0x00000020 | 0x00000040);
        if (!string.IsNullOrEmpty(title)) dlg.SetTitle(title);
        int hr = dlg.Show(IntPtr.Zero);
        if (hr != 0) return "";
        IShellItem item;
        dlg.GetResult(out item);
        string path;
        item.GetDisplayName(0x80058000, out path);
        return path ?? "";
    }
}
'@
try {
    Add-Type -TypeDefinition $code -ErrorAction Stop
    $selected = [ArturitoFolderPicker]::Pick($env:ARTURITO_PICK_TITLE)
    if ($selected) { [Console]::Out.Write($selected) }
} catch {
    Add-Type -AssemblyName System.Windows.Forms
    $owner = New-Object System.Windows.Forms.Form
    $owner.TopMost = $true
    $owner.StartPosition = 'CenterScreen'
    $owner.ShowInTaskbar = $false
    $owner.Opacity = 0
    $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
    $dlg.Description = $env:ARTURITO_PICK_TITLE
    $dlg.ShowNewFolderButton = $false
    $res = $dlg.ShowDialog($owner)
    $owner.Dispose()
    if ($res -eq [System.Windows.Forms.DialogResult]::OK) {
        [Console]::Out.Write($dlg.SelectedPath)
    }
}
`

const winProfileFilePickerScript = `
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$owner = New-Object System.Windows.Forms.Form
$owner.TopMost = $true
$owner.StartPosition = 'CenterScreen'
$owner.ShowInTaskbar = $false
$owner.Opacity = 0
$dlg = New-Object System.Windows.Forms.OpenFileDialog
$dlg.Title = $env:ARTURITO_PICK_TITLE
$dlg.Filter = 'Arturito profiles (*.profile.json;*.json)|*.profile.json;*.json|All files (*.*)|*.*'
$dlg.CheckFileExists = $true
$res = $dlg.ShowDialog($owner)
$owner.Dispose()
if ($res -eq [System.Windows.Forms.DialogResult]::OK) {
    [Console]::Out.Write($dlg.FileName)
}
`

func pickNativeDirectory(ctx context.Context, title string) (pickPathResult, error) {
	if strings.TrimSpace(title) == "" {
		title = "Select local repository folder"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	switch runtime.GOOS {
	case "windows":
		return runPickerCmd(ctx, title, "powershell", "-NoProfile", "-STA", "-Command", winModernFolderPickerScript)
	case "darwin":
		return runPickerCmd(ctx, title, "osascript", "-e", `try`, "-e", `POSIX path of (choose folder with prompt (system attribute "ARTURITO_PICK_TITLE"))`, "-e", `on error number -128`, "-e", `""`, "-e", `end try`)
	default:
		if _, err := exec.LookPath("zenity"); err == nil {
			return runPickerCmd(ctx, title, "zenity", "--file-selection", "--directory", "--title="+title)
		}
		if _, err := exec.LookPath("kdialog"); err == nil {
			return runPickerCmd(ctx, title, "kdialog", "--getexistingdirectory", ".", "--title", title)
		}
		return pickPathResult{}, errors.New("no native folder picker found (install zenity or kdialog, or paste the path directly)")
	}
}

func pickNativeProfileFile(ctx context.Context, title string) (pickPathResult, error) {
	if strings.TrimSpace(title) == "" {
		title = "Select Arturito profile (.profile.json)"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	switch runtime.GOOS {
	case "windows":
		return runPickerCmd(ctx, title, "powershell", "-NoProfile", "-STA", "-Command", winProfileFilePickerScript)
	case "darwin":
		return runPickerCmd(ctx, title, "osascript", "-e", `try`, "-e", `POSIX path of (choose file of type {"json"} with prompt (system attribute "ARTURITO_PICK_TITLE"))`, "-e", `on error number -128`, "-e", `""`, "-e", `end try`)
	default:
		if _, err := exec.LookPath("zenity"); err == nil {
			return runPickerCmd(ctx, title, "zenity", "--file-selection", "--title="+title, "--file-filter=JSON files | *.json")
		}
		if _, err := exec.LookPath("kdialog"); err == nil {
			return runPickerCmd(ctx, title, "kdialog", "--getopenfilename", ".", "*.json | Arturito profile", "--title", title)
		}
		return pickPathResult{}, errors.New("no native file picker found (install zenity or kdialog, or paste the path directly)")
	}
}

func runPickerCmd(ctx context.Context, title, name string, args ...string) (pickPathResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(cmd.Environ(), "ARTURITO_PICK_TITLE="+title)
	out, err := cmd.Output()
	selected := strings.TrimSpace(string(out))
	if err != nil {
		if selected == "" && ctx.Err() == nil {
			return pickPathResult{Cancelled: true}, nil
		}
		return pickPathResult{}, err
	}
	if selected == "" {
		return pickPathResult{Cancelled: true}, nil
	}
	return pickPathResult{Path: selected}, nil
}
