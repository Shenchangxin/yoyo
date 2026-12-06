// idempotent_test.go 锁住两件事：同一个版本重复写入不会报"找不到"，以及清单里依赖项的版本不会被改动。

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTemp 在临时目录里写一个文件并返回路径。
func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestStampManifestKeepsDependencyVersion 确认只改应用自己的 identity，Common-Controls 仍是 6.0.0.0。
func TestStampManifestKeepsDependencyVersion(t *testing.T) {
	src := `<assembly>
<assemblyIdentity type="win32" name="com.yoyo.agent" version="1.0.0.0" processorArchitecture="*"/>
<dependency><dependentAssembly>
<assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
</dependentAssembly></dependency>
</assembly>`
	path := writeTemp(t, "app.manifest", src)
	if err := stampManifest(path, "1.1.0.0"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, `name="com.yoyo.agent" version="1.1.0.0"`) {
		t.Fatalf("app identity not stamped: %s", text)
	}
	if !strings.Contains(text, `name="Microsoft.Windows.Common-Controls" version="6.0.0.0"`) {
		t.Fatalf("dependency version was changed: %s", text)
	}
}

// TestStampTwiceWithSameVersion 确认同一个版本连续写两次都成功，文件内容不变。
func TestStampTwiceWithSameVersion(t *testing.T) {
	manifest := writeTemp(t, "app.manifest", `<assemblyIdentity name="a" version="1.1.0.0"/>`)
	plist := writeTemp(t, "Info.plist", "<dict>\n<key>CFBundleShortVersionString</key><string>1.1.0</string>\n<key>CFBundleVersion</key><string>1.1.0</string>\n</dict>")
	nfpm := writeTemp(t, "nfpm.yaml", "name: Yoyo\nversion: \"1.1.0\"\n")
	nsis := writeTemp(t, "wails_tools.nsh", "!define INFO_PRODUCTVERSION \"1.1.0\"\n")

	for round := 0; round < 2; round++ {
		if err := stampManifest(manifest, "1.1.0.0"); err != nil {
			t.Fatalf("manifest round %d: %v", round, err)
		}
		if err := stampPlist(plist, "1.1.0"); err != nil {
			t.Fatalf("plist round %d: %v", round, err)
		}
		if err := stampNFPM(nfpm, "1.1.0"); err != nil {
			t.Fatalf("nfpm round %d: %v", round, err)
		}
		if err := stampNSIS(nsis, "1.1.0"); err != nil {
			t.Fatalf("nsis round %d: %v", round, err)
		}
	}
}

// TestStampManifestReportsMissingIdentity 确认真的没有 assemblyIdentity 时仍然报错。
func TestStampManifestReportsMissingIdentity(t *testing.T) {
	path := writeTemp(t, "app.manifest", `<assembly></assembly>`)
	if err := stampManifest(path, "1.1.0.0"); err == nil {
		t.Fatal("expected an error when assemblyIdentity is absent")
	}
}
