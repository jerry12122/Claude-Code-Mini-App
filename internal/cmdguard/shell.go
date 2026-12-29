// Package cmdguard 判斷 agent 要跑的指令需不需要別人先看過：看得懂又無害的直接放行，其餘交給審查。
// 這是防失手與簡單攻擊的安全帶，不是沙箱；指令包在腳本裡就看不到。
package cmdguard

import (
	"path/filepath"
	"regexp"
	"strings"
)

// word 是展開後的一個字。static 為假代表含有這裡算不出來的內容（指令替換、未知變數…）。
type word struct {
	text   string
	static bool
	glob   bool
	append bool // 只用在重導向
}

type command struct {
	pos     int // 在原文的位置；迴圈展開時同一道指令會出現多次
	words   []word
	writes  []word // 重導向輸出的目的地
	next    *command
	dir     string // 執行時的資料夾；空字串代表不知道
	certain bool   // dir 確定就是執行時的位置，不是猜的
	always  bool   // 一定會執行，不看前面的指令成不成功
}

// script 是解析結果。ok 為假代表有看不懂的語法，呼叫端應交給審查。
type script struct {
	commands []*command
	comments map[int]string // 依位置，迴圈重讀時不重複計
	ok       bool
}

type parser struct {
	src     []rune
	pos     int
	vars    map[string]string
	poison  map[string]bool // 指派過不同值或值會變的變數，一律視為算不出來
	dir     string
	certain bool
	isDir   func(string) bool
	resolve func(dir, path string) string
	heredoc []string // 等下一個換行後要略過的 heredoc 結尾字
	inTick  bool     // 正在讀反引號裡面，下一個反引號是結尾
	loops   []loop
	now     changes // 正在處理的這道指令改了什麼
	chain   chain
	block   changes // if、迴圈、{ }、子 shell 裡改的，離開後就不確定
	depth   int     // 包了幾層
	out     script
}

// changes 是一道指令留給後面的影響。不一定會執行到的，過了那一段就當作不知道。
type changes struct {
	cd   bool
	vars []string
}

func (c *changes) add(o changes) {
	c.cd = c.cd || o.cd
	c.vars = append(c.vars, o.vars...)
}

// chain 是用 && 與 || 串起來的一段。
type chain struct {
	later bool    // 前面還有別的指令，不一定會執行
	or    bool    // 出現過 ||
	open  bool    // 剛讀完 &&、||、|，換行不算結束
	maybe changes // 不一定會執行的
	all   changes
}

func (p *parser) settle(c *changes) {
	if c.cd {
		p.dir, p.certain = "", false
	}
	for _, v := range c.vars {
		p.poison[v] = true
		delete(p.vars, v)
	}
	*c = changes{}
}

// operator 處理兩道指令之間的連接方式。
func (p *parser) operator(op string) {
	switch op {
	case "&&":
		p.chain.later, p.chain.open = true, true
	case "||":
		p.settle(&p.chain.maybe)
		p.chain.later, p.chain.or, p.chain.open = true, true, true
	case "|":
		p.chain.open = true
	case "&": // 背景執行的影響不會留下來
		p.settle(&p.chain.all)
		p.chain = chain{}
	default:
		p.settle(&p.chain.maybe)
		p.chain = chain{}
	}
}

// nested 讀子 shell 或指令替換：裡面的 cd 與變數不影響外面。
func (p *parser) nested(close rune) {
	dir, certain, ch, block, depth := p.dir, p.certain, p.chain, p.block, p.depth
	p.chain, p.block, p.depth = chain{}, changes{}, 1
	p.list(close)
	p.expect(close)
	p.settle(&p.block)
	p.dir, p.certain, p.chain, p.block, p.depth = dir, certain, ch, block, depth
	p.chain.open = false
}

// loop 是正在讀的迴圈。值都固定的 for 會照每個值重讀一次，其他迴圈只讀一次。
type loop struct {
	name   string
	values []string
	body   int
}

const maxCommands = 2000 // 迴圈展開的上限

func parseShell(src, dir string, certain bool, vars map[string]string, resolve func(dir, path string) string, isDir func(string) bool) script {
	p := &parser{src: []rune(strings.ReplaceAll(src, "\r\n", "\n")), vars: map[string]string{}, poison: map[string]bool{}, dir: dir, certain: certain, resolve: resolve, isDir: isDir}
	for k, v := range vars {
		p.vars[k] = v
	}
	p.out.ok, p.out.comments = true, map[int]string{}
	p.list(0)
	if p.pos < len(p.src) || len(p.out.commands) >= maxCommands {
		p.out.ok = false // 多出來的 )，或迴圈太多
	}
	return p.out
}

func (p *parser) peek(n int) rune {
	if p.pos+n < len(p.src) {
		return p.src[p.pos+n]
	}
	return 0
}

// list 讀一串指令，直到檔尾或 close（")"、"`"）。
func (p *parser) list(close rune) {
	cur := &command{}
	var piped *command
	end := func(pipe bool) {
		if len(cur.words) == 0 && len(cur.writes) == 0 {
			if !pipe {
				piped = nil
			}
			return
		}
		p.enter(cur)
		cur.dir, cur.certain, cur.always = p.dir, p.certain, !p.chain.later && p.depth == 0
		p.out.commands = append(p.out.commands, cur)
		if piped != nil {
			piped.next = cur
		}
		p.now = changes{}
		p.effect(cur)
		if pipe || piped != nil || p.chain.or {
			p.settle(&p.now) // 管線裡的不會留下來；|| 之後的不知道有沒有執行
		} else {
			p.chain.all.add(p.now)
			if p.chain.later {
				p.chain.maybe.add(p.now)
			}
			if p.depth > 0 {
				p.block.add(p.now)
			}
		}
		piped = nil
		if pipe {
			piped = cur
		}
		cur = &command{}
	}
	for len(p.out.commands) < maxCommands {
		if p.pos >= len(p.src) || p.src[p.pos] == ')' || p.src[p.pos] == '`' && p.inTick {
			at := p.pos
			end(false)
			p.operator(";")
			if p.pos != at {
				continue // 剛讀完的是 done，迴圈還有下一個值
			}
			if p.peek(0) == ')' && close != ')' {
				p.out.ok = false
			}
			return
		}
		c := p.src[p.pos]
		switch {
		case c == ' ' || c == '\t':
			p.pos++
		case c == '\\' && p.peek(1) == '\n':
			p.pos += 2
		case c == '\n':
			p.pos++
			if len(cur.words)+len(cur.writes) > 0 || !p.chain.open {
				end(false)
				p.operator(";")
			}
			p.skipHeredocs()
		case c == ';' || c == '&' && p.peek(1) != '>':
			op := string(c)
			p.pos++
			if p.peek(0) == c {
				op += string(c)
				p.pos++
			}
			end(false)
			p.operator(op)
		case c == '|':
			p.pos++
			if p.peek(0) == '|' {
				p.pos++
				end(false)
				p.operator("||")
				break
			}
			if p.peek(0) == '&' {
				p.pos++
			}
			end(true)
			p.operator("|")
		case c == '#':
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
			p.out.comments[start] = string(p.src[start:p.pos])
		case c == '(':
			if p.peek(1) == ')' {
				p.out.ok = false // 函式定義：呼叫時的資料夾與變數不是現在這些
			}
			p.pos++
			p.nested(')')
		case c == '<' || c == '>' || c == '&':
			p.redirect(cur)
		default:
			if len(cur.words) == 0 {
				cur.pos = p.pos
			}
			w := p.word()
			// 2>file：數字後面緊接重導向時是檔案代號，不是參數。
			if n := p.peek(0); (n == '>' || n == '<') && w.static && strings.Trim(w.text, "0123456789") == "" {
				p.redirect(cur)
				continue
			}
			cur.words = append(cur.words, w)
			p.chain.open = false
		}
	}
}

// enter 記住目前包在幾層 if、迴圈或 { } 裡。
func (p *parser) enter(c *command) {
	for _, w := range c.words {
		switch w.text {
		case "if", "while", "until", "for", "select", "case", "{":
			p.depth++
		case "else", "elif":
			p.settle(&p.block)
		case "fi", "done", "esac", "}":
			p.depth = max(p.depth-1, 0)
			p.settle(&p.block)
		}
		if !keywords[w.text] {
			return
		}
	}
}

func (p *parser) expect(c rune) {
	if p.peek(0) != c {
		p.out.ok = false
		return
	}
	p.pos++
}

func (p *parser) redirect(cur *command) {
	op := ""
	for strings.ContainsRune("<>&|", p.peek(0)) && len(op) < 3 && p.pos < len(p.src) {
		op += string(p.src[p.pos])
		p.pos++
	}
	if strings.HasPrefix(op, "<<") && op != "<<<" {
		if p.peek(0) == '-' {
			p.pos++
		}
		p.blanks()
		p.heredoc = append(p.heredoc, p.word().text)
		return
	}
	if p.peek(0) == '(' { // <(…)、>(…)
		p.out.ok = false
		return
	}
	p.blanks()
	target := p.word()
	// >> 是接在舊內容後面，不算這道指令產生的檔案，但一樣是寫入。
	target.append = strings.Contains(op, ">>")
	if strings.Contains(op, ">") && !(strings.HasSuffix(op, "&") && strings.Trim(target.text, "0123456789-") == "") {
		cur.writes = append(cur.writes, target)
	}
}

func (p *parser) blanks() {
	for p.peek(0) == ' ' || p.peek(0) == '\t' {
		p.pos++
	}
}

func (p *parser) skipHeredocs() {
	for _, delim := range p.heredoc {
		for p.pos < len(p.src) {
			start := p.pos
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
			line := string(p.src[start:p.pos])
			p.pos++
			if strings.TrimLeft(line, "\t") == delim {
				break
			}
		}
	}
	p.heredoc = nil
	p.pos = min(p.pos, len(p.src))
}

// word 讀一個字並展開看得懂的部分。
func (p *parser) word() word {
	var b strings.Builder
	w := word{static: true}
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case strings.ContainsRune(" \t\n;|&<>()", c) || c == '`' && p.inTick:
			w.text = b.String()
			return w
		case c == '\\':
			if n := p.peek(1); n != 0 && n != '\n' {
				b.WriteRune(n)
			}
			p.pos += 2
		case c == '\'':
			p.pos++
			for p.pos < len(p.src) && p.src[p.pos] != '\'' {
				b.WriteRune(p.src[p.pos])
				p.pos++
			}
			p.expect('\'')
		case c == '"':
			p.pos++
			for p.pos < len(p.src) && p.src[p.pos] != '"' {
				switch q := p.src[p.pos]; {
				case q == '\\' && strings.ContainsRune("$`\"\\\n", p.peek(1)):
					if p.peek(1) != '\n' {
						b.WriteRune(p.peek(1))
					}
					p.pos += 2
				case q == '$' || q == '`':
					p.expand(&b, &w)
				default:
					b.WriteRune(q)
					p.pos++
				}
			}
			p.expect('"')
		case c == '$' || c == '`':
			p.expand(&b, &w)
		case c == '~' && p.pos == start && (p.peek(1) == '/' || p.peek(1) == 0 || strings.ContainsRune(" \t\n;|&)", p.peek(1))):
			b.WriteString(p.vars["HOME"])
			p.pos++
		default:
			w.glob = w.glob || strings.ContainsRune("*?[", c)
			if c == '{' && p.pos+1 < len(p.src) && p.peek(1) != ' ' && p.peek(1) != '\n' {
				w.static = false // 大括號展開
			}
			b.WriteRune(c)
			p.pos++
		}
	}
	w.text = b.String()
	return w
}

// expand 處理 $ 與反引號；指令替換裡的內容也當成指令檢查。
func (p *parser) expand(b *strings.Builder, w *word) {
	if p.peek(0) == '$' && p.peek(1) == '(' && p.peek(2) == '(' { // $((算式))
		end := strings.Index(string(p.src[p.pos:]), "))")
		if end < 0 {
			p.out.ok = false
			p.pos = len(p.src)
			return
		}
		p.pos += len([]rune(string(p.src[p.pos:])[:end])) + 2
		b.WriteString("$(())")
		w.static = false
		return
	}
	if p.src[p.pos] == '`' || p.peek(1) == '(' {
		end := '`'
		p.pos++
		if p.src[p.pos-1] == '$' {
			end = ')'
			p.pos++
		}
		tick := p.inTick
		p.inTick = end == '`'
		p.nested(end)
		p.inTick = tick
		b.WriteString("$()")
		w.static = false
		return
	}
	p.pos++
	brace := p.peek(0) == '{'
	if brace {
		p.pos++
	}
	start := p.pos
	for p.pos < len(p.src) && (p.src[p.pos] == '_' || isAlnum(p.src[p.pos])) {
		p.pos++
	}
	name := string(p.src[start:p.pos])
	if name == "" && !brace {
		if n := p.peek(0); n != 0 && strings.ContainsRune("?!#@*$-", n) {
			p.pos++
			w.static = false
		}
		b.WriteString("$")
		return
	}
	plain := true
	if brace {
		for p.pos < len(p.src) && p.src[p.pos] != '}' {
			p.pos++
			plain = false
		}
		p.expect('}')
	}
	if v, ok := p.vars[name]; ok && plain {
		b.WriteString(v)
		return
	}
	b.WriteString("$" + name)
	w.static = false
}

func isAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

var assignRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=`)

// effect 套用這道指令對後面指令的影響：變數與所在資料夾。
func (p *parser) effect(c *command) {
	words := c.args()
	for _, w := range c.words {
		if w.text == "while" || w.text == "until" {
			p.loops = append(p.loops, loop{})
		}
		if !keywords[w.text] {
			break
		}
	}
	if len(words) == 0 { // 只有指派
		for _, w := range c.words {
			p.assign(w)
		}
		return
	}
	switch words[0].text {
	case "export", "local", "declare", "readonly", "typeset":
		for _, w := range words[1:] {
			p.assign(w)
		}
	case "done":
		if len(p.loops) == 0 {
			return
		}
		l := &p.loops[len(p.loops)-1]
		if len(l.values) == 0 {
			delete(p.vars, l.name)
			p.loops = p.loops[:len(p.loops)-1]
			return
		}
		p.vars[l.name], l.values = l.values[0], l.values[1:]
		p.pos = l.body
		p.depth++
	case "for":
		l := loop{body: p.pos}
		fixed := len(words) > 3 && words[2].text == "in"
		for _, w := range words[min(3, len(words)):] {
			fixed = fixed && w.static && !w.glob
			l.values = append(l.values, w.text)
		}
		if len(words) > 1 {
			l.name = words[1].text
		}
		if fixed && !p.poison[l.name] {
			p.vars[l.name], l.values = l.values[0], l.values[1:]
		} else {
			p.poison[l.name], l.values = true, nil
			delete(p.vars, l.name)
		}
		p.loops = append(p.loops, l)
	case "select", "read", "mapfile", "readarray", "unset", "printf", "getopts":
		for _, w := range words[1:] {
			p.poison[w.text] = true
			delete(p.vars, w.text)
		}
	case "cd":
		p.now.cd = true
		p.out.ok = p.out.ok && len(p.loops) == 0 // 迴圈下一圈會從別的地方開始
		dir := ""
		if len(words) == 2 && words[1].static && !words[1].glob {
			dir = p.resolve(p.dir, words[1].text)
		}
		if dir == "" || !p.isDir(dir) {
			p.dir, p.certain = "", false
			return
		}
		p.dir, p.certain = dir, p.certain || isAbs(words[1].text)
	case "pushd", "popd":
		p.now.cd = true
		p.dir, p.certain = "", false
	}
}

func (p *parser) assign(w word) {
	m := assignRe.FindStringSubmatch(w.text)
	if m == nil {
		return
	}
	name, value := m[1], w.text[len(m[0]):]
	p.now.vars = append(p.now.vars, name)
	if old, again := p.vars[name]; again && old != value || p.poison[name] || !w.static {
		p.out.ok = p.out.ok && !(again && len(p.loops) > 0) // 迴圈前半段下一圈會拿到新的值
		p.poison[name] = true
		delete(p.vars, name)
		return
	}
	p.vars[name] = value
}

var keywords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "while": true, "until": true, "do": true, "!": true, "{": true, "}": true,
	"time": true, "command": true, "builtin": true, "nohup": true,
}

// args 去掉前面的控制字與單次環境變數，留下真正的指令與參數。
func (c *command) args() []word {
	ws := c.words
	for len(ws) > 0 {
		switch {
		case keywords[ws[0].text], assignRe.MatchString(ws[0].text):
			ws = ws[1:]
		case ws[0].text == "timeout" && len(ws) > 2:
			ws = ws[1:]
			for len(ws) > 1 && strings.HasPrefix(ws[0].text, "-") {
				ws = ws[1:]
			}
			ws = ws[1:]
		default:
			return ws
		}
	}
	return nil
}

func isAbs(p string) bool {
	return strings.HasPrefix(p, "/") || filepath.IsAbs(p)
}

// program 回傳小寫的程式名稱，去掉路徑與 .exe。
func program(s string) string {
	s = strings.ToLower(s[strings.LastIndexAny(s, `/\`)+1:])
	return strings.TrimSuffix(s, ".exe")
}
