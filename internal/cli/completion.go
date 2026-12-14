package cli

import (
	"fmt"
	"io"
	"strings"
)

const completionUsageText = `Usage: brewbox completion <zsh|bash|fish>

Generate shell completion scripts for zsh, bash, or fish

Examples:
  # zsh (current session / ~/.zshrc)
  eval "$(brewbox completion zsh)"

  # zsh (fpath)
  brewbox completion zsh > "${fpath[1]}/_brewbox"

  # bash (~/.bashrc or ~/.bash_profile)
  eval "$(brewbox completion bash)"

  # fish (~/.config/fish/config.fish)
  brewbox completion fish | source

Flags:
  -h, --help  Show help
`

const supportedCompletionShells = "zsh, bash, fish"

func runCompletion(args []string, out outputStreams) int {
	shell, showHelp, err := parseCompletionArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox completion: %v\nRun 'brewbox completion --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, completionUsageText); err != nil {
			return 1
		}
		return 0
	}

	var script string
	switch shell {
	case "zsh":
		script = zshCompletionScript
	case "bash":
		script = bashCompletionScript
	case "fish":
		script = fishCompletionScript
	default:
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox completion: unsupported shell %q (supported: %s)\nRun 'brewbox completion --help' for usage.\n", shell, supportedCompletionShells); writeErr != nil {
			return 1
		}
		return 2
	}

	if _, err := io.WriteString(out.stdout, script); err != nil {
		return 1
	}
	return 0
}

func parseCompletionArgs(args []string) (string, bool, error) {
	var shell string
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return "", true, nil
		case strings.HasPrefix(arg, "-"):
			return "", false, fmt.Errorf("unknown flag %q", arg)
		default:
			if shell != "" {
				return "", false, fmt.Errorf("unexpected argument %q", arg)
			}
			shell = arg
		}
	}

	if strings.TrimSpace(shell) == "" {
		return "", false, fmt.Errorf("missing shell argument (supported: %s)", supportedCompletionShells)
	}
	return shell, false, nil
}

const zshCompletionScript = `#compdef brewbox bbox

_brewbox() {
  local state line
  typeset -A opt_args
  local -a commands
  commands=(
    'init:Create brewbox.json, initialize .brewbox/, and update .gitignore'
    'add:Add a package to brewbox.json and install it'
    'pin:Extract and pin an exact formula version into .brewbox/tap/'
    'remove:Remove a package from brewbox.json and its shim (or uninstall if isolated)'
    'install:Reconcile .brewbox/ and host Homebrew packages with brewbox.json'
    'update:Upgrade isolated packages in .brewbox/ and refresh brewbox.lock'
    'shell:Start an interactive subshell with the project environment'
    'shellenv:Print POSIX shell export commands for the project environment'
    'run:Run a single command inside the project environment'
    'with:Run a command with temporary Homebrew formula shims (no brewbox.json)'
    'generate:Generate integration files for tools like direnv'
    'import:Import Homebrew formulas from a Brewfile into brewbox.json'
    'export:Export brewbox.json packages to a Brewfile'
    'status:Show active prefix, mode, shims, declared packages, and drift'
    'doctor:Diagnose host Homebrew, shims, prefix health, and relocatability'
    'clean:Prune unused isolated packages or reset .brewbox/'
    'global:Manage user-wide default packages and config'
    'completion:Generate shell completion scripts for zsh, bash, or fish'
  )

  _arguments -C \
    '(-h --help)'{-h,--help}'[Show help]' \
    '(-v --version)'{-v,--version}'[Show version]' \
    '1:command:->command' \
    '*::arg:->args'

  case "$state" in
    command)
      _describe -t commands 'brewbox commands' commands
      ;;
    args)
      case "$words[1]" in
        add)
          _arguments \
            '(--isolated)--host[Install via host Homebrew and expose via .brewbox/host-shims/ (default)]' \
            '(--host)--isolated[Install into project .brewbox/ prefix instead of host Homebrew]' \
            '--version[Pin a Homebrew versioned formula]:version:' \
            '--allow-source-build[Allow compiling non-relocatable isolated formulas from source]' \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:package:'
          ;;
        clean)
          _arguments \
            '--reset[Remove .brewbox/ completely]' \
            '(-h --help)'{-h,--help}'[Show help]'
          ;;
        completion)
          local -a shells
          shells=(
            'zsh:Generate zsh completion script'
            'bash:Generate bash completion script'
            'fish:Generate fish completion script'
          )
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:shell:->shell'
          if [[ "$state" == "shell" ]]; then
            _describe -t shells 'shells' shells
          fi
          ;;
        pin)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:package@version:'
          ;;
        remove)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:package:'
          ;;
        run)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]' \
            '*::command:_normal'
          ;;
        with)
          local dash_idx
          dash_idx=$words[(i)--]
          if (( dash_idx < CURRENT )); then
            shift dash_idx words
            (( CURRENT -= dash_idx ))
            _normal
          else
            _arguments \
              '(-y --yes)'{-y,--yes}'[Install missing formulas without prompting]' \
              '(-h --help)'{-h,--help}'[Show help]' \
              '*:package:'
          fi
          ;;
        install)
          _arguments \
            '--frozen[Fail if brewbox.lock is missing or out of sync with brewbox.json]' \
            '--allow-source-build[Allow compiling non-relocatable isolated formulas from source]' \
            '(-h --help)'{-h,--help}'[Show help]'
          ;;
        update)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]' \
            '*:package:'
          ;;
        generate)
          local -a targets
          targets=(
            'direnv:Generate a .envrc file for direnv'
          )
          _arguments \
            '--force[Overwrite an existing generated file]' \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:target:->target'
          if [[ "$state" == "target" ]]; then
            _describe -t targets 'targets' targets
          fi
          ;;
        import)
          _arguments \
            '(--isolated)--host[Mark imported packages as host packages (default)]' \
            '(--host)--isolated[Mark imported packages as isolated packages]' \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:Brewfile:_files'
          ;;
        export)
          _arguments \
            '--brewfile[Export in Homebrew Brewfile format]' \
            '(-o --output)'{-o,--output}'[Write output to a file instead of stdout]:path:_files' \
            '(-h --help)'{-h,--help}'[Show help]'
          ;;
        global)
          local -a global_commands
          global_commands=(
            'init:Create the global brewbox.json config file'
            'add:Add a package to the global brewbox.json'
            'remove:Remove a package from the global brewbox.json'
            'list:Show the global config path and declared defaults'
            'path:Print the resolved global config path'
          )
          _arguments -C \
            '(-h --help)'{-h,--help}'[Show help]' \
            '1:subcommand:->global_cmd' \
            '*::arg:->global_args'
          case "$state" in
            global_cmd)
              _describe -t global_commands 'global subcommands' global_commands
              ;;
            global_args)
              case "$words[1]" in
                add)
                  _arguments \
                    '(--isolated)--host[Use host Homebrew and expose via .brewbox/host-shims/ (default)]' \
                    '(--host)--isolated[Install into project .brewbox/ prefix instead of host Homebrew]' \
                    '--version[Pin a Homebrew versioned formula]:version:' \
                    '(-h --help)'{-h,--help}'[Show help]' \
                    '1:package:'
                  ;;
                remove)
                  _arguments \
                    '(-h --help)'{-h,--help}'[Show help]' \
                    '1:package:'
                  ;;
                init|list|path)
                  _arguments \
                    '(-h --help)'{-h,--help}'[Show help]'
                  ;;
              esac
              ;;
          esac
          ;;
        init|shell|shellenv|status|doctor)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help]'
          ;;
      esac
      ;;
  esac
}

if [ "$funcstack[1]" = "_brewbox" ]; then
  _brewbox "$@"
elif (( $+functions[compdef] )); then
  compdef _brewbox brewbox bbox
fi
`

const bashCompletionScript = `_brewbox_completions() {
  local cur prev cmd
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev=""
  if [ "$COMP_CWORD" -gt 0 ]; then
    prev="${COMP_WORDS[COMP_CWORD-1]}"
  fi

  local commands="init add pin remove install update shell shellenv run with generate import export status doctor clean global completion"
  local global_flags="-h --help -v --version"

  if [ "$COMP_CWORD" -eq 1 ]; then
    if [[ "$cur" == -* ]]; then
      COMPREPLY=( $(compgen -W "${global_flags}" -- "$cur") )
    else
      COMPREPLY=( $(compgen -W "${commands}" -- "$cur") )
    fi
    return 0
  fi

  cmd="${COMP_WORDS[1]}"
  case "$cmd" in
    add)
      if [ "$prev" = "--version" ]; then
        return 0
      fi
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "--host --isolated --version --allow-source-build -h --help" -- "$cur") )
      fi
      ;;
    clean)
      COMPREPLY=( $(compgen -W "--reset -h --help" -- "$cur") )
      ;;
    completion)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
      elif [ "$COMP_CWORD" -eq 2 ]; then
        COMPREPLY=( $(compgen -W "zsh bash fish" -- "$cur") )
      fi
      ;;
    install)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "--frozen --allow-source-build -h --help" -- "$cur") )
      fi
      ;;
    generate)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "--force -h --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "direnv" -- "$cur") )
      fi
      ;;
    import)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "--host --isolated -h --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -f -- "$cur") )
      fi
      ;;
    export)
      if [ "$prev" = "--output" ] || [ "$prev" = "-o" ]; then
        COMPREPLY=( $(compgen -f -- "$cur") )
        return 0
      fi
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "--brewfile --output -o -h --help" -- "$cur") )
      fi
      ;;
    global)
      if [ "$COMP_CWORD" -eq 2 ]; then
        if [[ "$cur" == -* ]]; then
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
        else
          COMPREPLY=( $(compgen -W "init add remove list path" -- "$cur") )
        fi
        return 0
      fi
      case "${COMP_WORDS[2]}" in
        add)
          if [ "$prev" = "--version" ]; then
            return 0
          fi
          if [[ "$cur" == -* ]]; then
            COMPREPLY=( $(compgen -W "--host --isolated --version -h --help" -- "$cur") )
          fi
          ;;
        init|remove|list|path)
          if [[ "$cur" == -* ]]; then
            COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
          fi
          ;;
      esac
      ;;
    with)
      local i saw_sep=0
      for ((i = 2; i < COMP_CWORD; i++)); do
        if [ "${COMP_WORDS[i]}" = "--" ]; then
          saw_sep=1
          break
        fi
      done
      if [ "$saw_sep" -eq 0 ] && [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "-y --yes -h --help" -- "$cur") )
      fi
      ;;
    init|pin|remove|update|shell|shellenv|run|status|doctor)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
      fi
      ;;
  esac
}

complete -F _brewbox_completions brewbox bbox
`

const fishCompletionScript = `complete -c brewbox -f

complete -c brewbox -n '__fish_use_subcommand' -s h -l help -d 'Show help'
complete -c brewbox -n '__fish_use_subcommand' -s v -l version -d 'Show version'

complete -c brewbox -n '__fish_use_subcommand' -a init -d 'Create brewbox.json, initialize .brewbox/, and update .gitignore'
complete -c brewbox -n '__fish_use_subcommand' -a add -d 'Add a package to brewbox.json and install it'
complete -c brewbox -n '__fish_use_subcommand' -a pin -d 'Extract and pin an exact formula version into .brewbox/tap/'
complete -c brewbox -n '__fish_use_subcommand' -a remove -d 'Remove a package from brewbox.json and its shim (or uninstall if isolated)'
complete -c brewbox -n '__fish_use_subcommand' -a install -d 'Reconcile .brewbox/ and host Homebrew packages with brewbox.json'
complete -c brewbox -n '__fish_use_subcommand' -a update -d 'Upgrade isolated packages in .brewbox/ and refresh brewbox.lock'
complete -c brewbox -n '__fish_use_subcommand' -a shell -d 'Start an interactive subshell with the project environment'
complete -c brewbox -n '__fish_use_subcommand' -a shellenv -d 'Print POSIX shell export commands for the project environment'
complete -c brewbox -n '__fish_use_subcommand' -a run -d 'Run a single command inside the project environment'
complete -c brewbox -n '__fish_use_subcommand' -a with -d 'Run a command with temporary Homebrew formula shims (no brewbox.json)'
complete -c brewbox -n '__fish_use_subcommand' -a generate -d 'Generate integration files for tools like direnv'
complete -c brewbox -n '__fish_use_subcommand' -a import -d 'Import Homebrew formulas from a Brewfile into brewbox.json'
complete -c brewbox -n '__fish_use_subcommand' -a export -d 'Export brewbox.json packages to a Brewfile'
complete -c brewbox -n '__fish_use_subcommand' -a status -d 'Show active prefix, mode, shims, declared packages, and drift'
complete -c brewbox -n '__fish_use_subcommand' -a doctor -d 'Diagnose host Homebrew, shims, prefix health, and relocatability'
complete -c brewbox -n '__fish_use_subcommand' -a clean -d 'Prune unused isolated packages or reset .brewbox/'
complete -c brewbox -n '__fish_use_subcommand' -a global -d 'Manage user-wide default packages and config'
complete -c brewbox -n '__fish_use_subcommand' -a completion -d 'Generate shell completion scripts for zsh, bash, or fish'

complete -c brewbox -n '__fish_seen_subcommand_from add' -l host -d 'Install via host Homebrew and expose via .brewbox/host-shims/ (default)'
complete -c brewbox -n '__fish_seen_subcommand_from add' -l isolated -d 'Install into project .brewbox/ prefix instead of host Homebrew'
complete -c brewbox -n '__fish_seen_subcommand_from add' -l version -r -d 'Pin a Homebrew versioned formula'
complete -c brewbox -n '__fish_seen_subcommand_from add' -l allow-source-build -d 'Allow compiling non-relocatable isolated formulas from source'
complete -c brewbox -n '__fish_seen_subcommand_from add' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from clean' -l reset -d 'Remove .brewbox/ completely'
complete -c brewbox -n '__fish_seen_subcommand_from clean' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from zsh bash fish' -a zsh -d 'Generate zsh completion script'
complete -c brewbox -n '__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from zsh bash fish' -a bash -d 'Generate bash completion script'
complete -c brewbox -n '__fish_seen_subcommand_from completion; and not __fish_seen_subcommand_from zsh bash fish' -a fish -d 'Generate fish completion script'
complete -c brewbox -n '__fish_seen_subcommand_from completion' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from install' -l frozen -d 'Fail if brewbox.lock is missing or out of sync with brewbox.json'
complete -c brewbox -n '__fish_seen_subcommand_from install' -l allow-source-build -d 'Allow compiling non-relocatable isolated formulas from source'
complete -c brewbox -n '__fish_seen_subcommand_from install' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from generate; and not __fish_seen_subcommand_from direnv' -a direnv -d 'Generate a .envrc file for direnv'
complete -c brewbox -n '__fish_seen_subcommand_from generate' -l force -d 'Overwrite an existing generated file'
complete -c brewbox -n '__fish_seen_subcommand_from generate' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from import' -l host -d 'Mark imported packages as host packages (default)'
complete -c brewbox -n '__fish_seen_subcommand_from import' -l isolated -d 'Mark imported packages as isolated packages'
complete -c brewbox -n '__fish_seen_subcommand_from import' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from export' -l brewfile -d 'Export in Homebrew Brewfile format'
complete -c brewbox -n '__fish_seen_subcommand_from export' -s o -l output -r -F -d 'Write output to a file instead of stdout'
complete -c brewbox -n '__fish_seen_subcommand_from export' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from global; and not __fish_seen_subcommand_from init add remove list path' -a init -d 'Create the global brewbox.json config file'
complete -c brewbox -n '__fish_seen_subcommand_from global; and not __fish_seen_subcommand_from init add remove list path' -a add -d 'Add a package to the global brewbox.json'
complete -c brewbox -n '__fish_seen_subcommand_from global; and not __fish_seen_subcommand_from init add remove list path' -a remove -d 'Remove a package from the global brewbox.json'
complete -c brewbox -n '__fish_seen_subcommand_from global; and not __fish_seen_subcommand_from init add remove list path' -a list -d 'Show the global config path and declared defaults'
complete -c brewbox -n '__fish_seen_subcommand_from global; and not __fish_seen_subcommand_from init add remove list path' -a path -d 'Print the resolved global config path'
complete -c brewbox -n '__fish_seen_subcommand_from global; and __fish_seen_subcommand_from add' -l host -d 'Use host Homebrew and expose via .brewbox/host-shims/ (default)'
complete -c brewbox -n '__fish_seen_subcommand_from global; and __fish_seen_subcommand_from add' -l isolated -d 'Install into project .brewbox/ prefix instead of host Homebrew'
complete -c brewbox -n '__fish_seen_subcommand_from global; and __fish_seen_subcommand_from add' -l version -r -d 'Pin a Homebrew versioned formula'
complete -c brewbox -n '__fish_seen_subcommand_from global' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from with' -s y -l yes -d 'Install missing formulas without prompting'
complete -c brewbox -n '__fish_seen_subcommand_from with' -s h -l help -d 'Show help'

complete -c brewbox -n '__fish_seen_subcommand_from init pin remove update shell shellenv run status doctor' -s h -l help -d 'Show help'

complete -c bbox -w brewbox
`
