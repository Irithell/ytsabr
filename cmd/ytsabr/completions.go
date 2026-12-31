package main

import (
	"fmt"
	"strings"

	"github.com/Irithell/ytsabr/internal/errors"
)

// scripts holds the completion script of every shell, without its commands.
var scripts = map[string]string{
	"bash": `# bash completion for ytsabr: source <(ytsabr completions bash)
_ytsabr() {
    local cur=${COMP_WORDS[COMP_CWORD]}
    if [[ $COMP_CWORD -eq 1 ]]; then
        COMPREPLY=($(compgen -W "%[1]s" -- "$cur"))
    elif [[ ${COMP_WORDS[1]} == completions ]]; then
        COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur"))
    elif [[ $cur == -* ]]; then
        COMPREPLY=($(compgen -W "$(ytsabr "${COMP_WORDS[1]}" -h 2>/dev/null | sed -n 's/^ *\(--[^ ]*\).*/\1/p')" -- "$cur"))
    else
        COMPREPLY=($(compgen -f -- "$cur"))
    fi
}
complete -o filenames -o bashdefault -F _ytsabr ytsabr
`,
	"zsh": `#compdef ytsabr
# zsh completion for ytsabr: source <(ytsabr completions zsh), or save as _ytsabr in $fpath
_ytsabr() {
    if (( CURRENT == 2 )); then
        compadd -- %[1]s
    elif [[ $words[2] == completions ]]; then
        compadd -- bash zsh fish
    elif [[ $PREFIX == -* ]]; then
        local -a flags
        flags=(${(f)"$(ytsabr $words[2] -h 2>/dev/null | sed -n 's/^ *\(--[^ ]*\).*/\1/p')"})
        compadd -- $flags
    else
        _files
    fi
}
if [[ $funcstack[1] == _ytsabr ]]; then
    _ytsabr "$@"
else
    compdef _ytsabr ytsabr
fi
`,
	"fish": `# fish completion for ytsabr: ytsabr completions fish | source
function __ytsabr_flags
    set -l cmd (commandline -opc)[2]
    ytsabr $cmd -h 2>/dev/null | string replace -rf -- '^ *(--\S+).*' '$1'
end
complete -c ytsabr -n __fish_use_subcommand -f -a "%[1]s"
complete -c ytsabr -n '__fish_seen_subcommand_from completions' -f -a "bash zsh fish"
complete -c ytsabr -n 'not __fish_use_subcommand; and string match -q -- "-*" (commandline -ct)' -f -a '(__ytsabr_flags)'
`,
}

// completions returns the completion script of one shell.
func completions(shells []string) (string, error) {
	if len(shells) != 1 || scripts[shells[0]] == "" {
		return "", errors.New(errors.InvalidRequest, "completions needs one shell: bash, zsh or fish")
	}
	var names []string
	for _, command := range commands {
		names = append(names, command.name)
	}
	return fmt.Sprintf(scripts[shells[0]], strings.Join(names, " ")), nil
}
