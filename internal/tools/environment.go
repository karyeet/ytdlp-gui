package tools

func Environment(bin, work string) []string {
	env := []string{"PATH=" + bin, "HOME=" + work, "TEMP=" + work, "TMP=" + work, "TMPDIR=" + work,
		"USERPROFILE=" + work, "APPDATA=" + work, "LOCALAPPDATA=" + work, "DENO_DIR=" + work,
		"DENO_NO_UPDATE_CHECK=1", "DENO_NO_PROMPT=1", "LANG=C.UTF-8"}
	env = platformEnvironment(env)
	return env
}
