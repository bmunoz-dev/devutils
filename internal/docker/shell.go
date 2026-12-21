package docker

// ShellExecArgs returns the arguments for `docker <args...>` that open an
// interactive shell in container id. shell is a single executable name
// (e.g. "zsh"); when empty, the container picks bash if it has it and sh
// otherwise.
//
// It is one exec on purpose. Trying bash and falling back to sh when the exit
// status is 126/127 does not work: `docker exec -it c bash` returns the status
// of the user's last command when the session ends, so a mistyped command
// (127) followed by Ctrl-D would open an unwanted second shell. Letting a
// tiny sh script pick the shell inside the container avoids looking at exit
// codes altogether.
func ShellExecArgs(id, shell string) []string {
	if shell != "" {
		return []string{"exec", "-it", id, shell}
	}
	return []string{"exec", "-it", id, "sh", "-c",
		"if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}
}
