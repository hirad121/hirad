package env

import (
	"fmt"
	"strings"
)

func collectConsole(sys System, n Native) Console {
	var enc string
	if sys.GOOS() == "windows" {
		enc = codePageName(n.CodePage)
	} else {
		enc = localeEncoding(sys)
	}
	c := Console{Encoding: enc}
	if enc != "" {
		c.UTF8 = boolPtr(enc == "utf-8")
	}
	return c
}

// codePageName names a Windows console code page; 0 means no console.
func codePageName(cp uint32) string {
	switch cp {
	case 0:
		return ""
	case 65001:
		return "utf-8"
	}
	return fmt.Sprintf("cp%d", cp)
}

// localeEncoding reads the first set of LC_ALL, LC_CTYPE, LANG (POSIX
// precedence). A UTF-8 locale gives "utf-8"; no locale set gives "" (unknown);
// anything else is "other".
func localeEncoding(sys System) string {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		v := strings.ToLower(sys.Getenv(k))
		if v == "" {
			continue
		}
		if strings.Contains(v, "utf-8") || strings.Contains(v, "utf8") {
			return "utf-8"
		}
		return "other"
	}
	return ""
}
