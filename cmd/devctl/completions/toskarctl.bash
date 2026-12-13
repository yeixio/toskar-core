# bash completion for toskarctl

_toskarctl() {
  local cur prev
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"

  if [[ ${COMP_CWORD} -eq 1 ]]; then
    COMPREPLY=($(compgen -W "version about paths ask chat chats research code projects connect tools models automations mcp join join-token network leave people import backup restore completion help" -- "$cur"))
    return
  fi

  case "${COMP_WORDS[1]}" in
    ask)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--model --profile --system --file --json-schema --max-tokens --temperature --timeout --memory --knowledge" -- "$cur"))
      elif [[ "$prev" == --file || "$prev" == --json-schema ]]; then
        COMPREPLY=($(compgen -f -- "$cur"))
      fi
      ;;
    mcp)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--url" -- "$cur"))
      fi
      ;;
    chat)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--resume --model --profile --file --project --swarm" -- "$cur"))
      elif [[ "$prev" == --file ]]; then
        COMPREPLY=($(compgen -f -- "$cur"))
      elif [[ "$prev" == --swarm ]]; then
        COMPREPLY=($(compgen -W "split race" -- "$cur"))
      fi
      ;;
    chats)
      if [[ ${COMP_CWORD} -eq 2 && "$cur" != -* ]]; then
        COMPREPLY=($(compgen -W "list search export" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--output --format --out" -- "$cur"))
      elif [[ "$prev" == --format ]]; then
        COMPREPLY=($(compgen -W "markdown json" -- "$cur"))
      elif [[ "$prev" == --out ]]; then
        COMPREPLY=($(compgen -f -- "$cur"))
      fi
      ;;
    research)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--out --model --timeout" -- "$cur"))
      elif [[ "$prev" == --out ]]; then
        COMPREPLY=($(compgen -f -- "$cur"))
      fi
      ;;
    code)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--with --model --resume --project --swarm" -- "$cur"))
      elif [[ "$prev" == --with ]]; then
        COMPREPLY=($(compgen -W "claude-code codex opencode" -- "$cur"))
      elif [[ "$prev" == --swarm ]]; then
        COMPREPLY=($(compgen -W "split race" -- "$cur"))
      fi
      ;;
    backup)
      if [[ ${COMP_CWORD} -eq 2 && "$cur" != -* ]]; then
        COMPREPLY=($(compgen -W "list now" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--output" -- "$cur"))
      fi
      ;;
    import)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--preview --project --output" -- "$cur"))
      elif [[ "$prev" == --output ]]; then
        COMPREPLY=($(compgen -W "text json" -- "$cur"))
      elif [[ "$prev" != --project ]]; then
        COMPREPLY=($(compgen -f -- "$cur"))
      fi
      ;;
    restore)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--data-dir" -- "$cur"))
      elif [[ "$prev" == --data-dir ]]; then
        COMPREPLY=($(compgen -d -- "$cur"))
      else
        COMPREPLY=($(compgen -f -- "$cur"))
      fi
      ;;
    projects)
      if [[ ${COMP_CWORD} -eq 2 && "$cur" != -* ]]; then
        COMPREPLY=($(compgen -W "list" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--output" -- "$cur"))
      fi
      ;;
    tools)
      if [[ ${COMP_CWORD} -eq 2 && "$cur" != -* ]]; then
        COMPREPLY=($(compgen -W "list show add test remove" -- "$cur"))
      elif [[ "$cur" == -* && "${COMP_WORDS[2]}" == add ]]; then
        COMPREPLY=($(compgen -W "--name --env --header" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--output" -- "$cur"))
      fi
      ;;
    connect)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "claude-code codex opencode aider continue cline roo-code zed jetbrains copilot" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--model --write" -- "$cur"))
      fi
      ;;
    join)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--server --token --fingerprint --name --wait --output" -- "$cur"))
      fi
      ;;
    join-token)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "create list revoke" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--ttl --output" -- "$cur"))
      fi
      ;;
    people)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "list add show set link keys devices rm activity" -- "$cur"))
      elif [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--role --disabled --email --name --username --password-stdin --must-change --disable --enable --revoke --transfer-to --yes --output" -- "$cur"))
      fi
      ;;
    network|leave)
      if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--output" -- "$cur"))
      fi
      ;;
    completion)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur"))
      fi
      ;;
    models)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "list install" -- "$cur"))
      elif [[ "${COMP_WORDS[2]}" == list ]]; then
        COMPREPLY=($(compgen -W "--installed --json" -- "$cur"))
      elif [[ "${COMP_WORDS[2]}" == install && "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "--node" -- "$cur"))
      fi
      ;;
    automations)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=($(compgen -W "list get parse create update delete run pause resume hook clear runs" -- "$cur"))
        return
      fi
      case "${COMP_WORDS[2]}" in
        create|update)
          case "$prev" in
            --schedule) COMPREPLY=($(compgen -W "once daily weekly monthly interval cron manual" -- "$cur")); return ;;
            --notify) COMPREPLY=($(compgen -W "always condition change none" -- "$cur")); return ;;
            --condition-kind) COMPREPLY=($(compgen -W "threshold available significant" -- "$cur")); return ;;
            --condition-op) COMPREPLY=($(compgen -W "below above" -- "$cur")); return ;;
            --after-when) COMPREPLY=($(compgen -W "succeeded notified" -- "$cur")); return ;;
            --trigger) COMPREPLY=($(compgen -W "page feed folder webhook after none" -- "$cur")); return ;;
            --weekday) COMPREPLY=($(compgen -W "weekdays 0 1 2 3 4 5 6" -- "$cur")); return ;;
          esac
          if [[ "$cur" == -* ]]; then
            COMPREPLY=($(compgen -W "--name --prompt --profile --model --schedule --at --every --weekday --day --cron --zone --tool --notify --condition-kind --condition-op --condition-value --save-folder --trigger --trigger-url --trigger-path --after --after-when --disabled" -- "$cur"))
          fi
          ;;
      esac
      ;;
  esac
}

complete -F _toskarctl toskarctl yggctl
