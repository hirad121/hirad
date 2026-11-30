package env

import "strings"

// Cwd describes the current folder. The path itself is never reported.
type Cwd struct {
	Class string `json:"class"` // normal, onedrive, dropbox, icloud, googledrive, network or "" (unknown)
}

// cwdClass guesses whether the current folder is inside a cloud-sync folder or
// on a network share. These are heuristics on the path; sync folders can lock
// files and damage a .git folder, which is why they are worth naming.
func cwdClass(goos, cwd string, getenv func(string) string) string {
	if cwd == "" {
		return ""
	}
	p := strings.ToLower(cwd)
	if goos == "windows" {
		p = strings.ReplaceAll(p, "/", `\`)
		if strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, `\\?\`) && !strings.HasPrefix(p, `\\.\`) {
			return "network"
		}
		for _, k := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
			if root := strings.ToLower(strings.TrimRight(getenv(k), `\/`)); root != "" && underPath(p, root, `\`) {
				return "onedrive"
			}
		}
		p = strings.ReplaceAll(p, `\`, "/")
	}
	switch {
	case strings.Contains(p, "/library/cloudstorage/onedrive"):
		return "onedrive"
	case strings.Contains(p, "/dropbox/") || strings.HasSuffix(p, "/dropbox") || strings.Contains(p, "/library/cloudstorage/dropbox"):
		return "dropbox"
	case strings.Contains(p, "/iclouddrive/") || strings.HasSuffix(p, "/iclouddrive") || strings.Contains(p, "/library/mobile documents/"):
		return "icloud"
	case strings.Contains(p, "/google drive/") || strings.Contains(p, "/my drive/") || strings.Contains(p, "/library/cloudstorage/googledrive"):
		return "googledrive"
	}
	return "normal"
}

// underPath reports whether p is root or inside it (p and root lower-cased).
func underPath(p, root, sep string) bool {
	return p == root || strings.HasPrefix(p, root+sep)
}
