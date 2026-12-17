package shell

// Result 為單次指令執行結果。
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}
