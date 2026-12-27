export EDITOR="nvim"
export SUDO_EDITOR="$EDITOR"
export SNACKS_GHOSTTY=true

HISTFILE=~/.history
HISTSIZE=10000
SAVEHIST=50000

# import aliases
[ -f ~/.zshrc_aliases ] && source ~/.zshrc_aliases

# import related work file
[ -f ~/.zshrc_work ] && source ~/.zshrc_work

# import secrets (API keys, tokens, etc.)
# Use SECRETS_PROFILE=work to load ~/.zshrc_secrets_work instead of default
# Load persisted profile preference, fallback to env var or empty
SECRETS_PROFILE_FILE="$HOME/.current_secrets_profile"
SECRETS_PROFILE="${SECRETS_PROFILE:-$(cat "$SECRETS_PROFILE_FILE" 2>/dev/null)}"
if [[ -n "$SECRETS_PROFILE" ]]; then
  [ -f ~/.zshrc_secrets_$SECRETS_PROFILE ] && source ~/.zshrc_secrets_$SECRETS_PROFILE
else
  [ -f ~/.zshrc_secrets ] && source ~/.zshrc_secrets
fi

# initialise completions with ZSH's compinit
autoload -Uz compinit && compinit

# Case-insensitive completions
zstyle ':completion:*' matcher-list 'm:{a-zA-Z}={A-Za-z}' 'r:|[._-]=* r:|=*' 'l:|=* r:|=*'

# Better completion UI
zstyle ':completion:*' menu select=2
zstyle ':completion:*' list-colors "${(s.:.)LS_COLORS}"
zstyle ':completion:*' group-name ''
zstyle ':completion:*' rehash true  # Auto-update PATH completions

# Zinit Plugin Manager (auto-installs if missing)
ZINIT_HOME="${XDG_DATA_HOME:-${HOME}/.local/share}/zinit/zinit.git"
if [[ ! -d "$ZINIT_HOME" ]]; then
  mkdir -p "$(dirname $ZINIT_HOME)"
  git clone https://github.com/zdharma-continuum/zinit.git "$ZINIT_HOME"
fi
source "${ZINIT_HOME}/zinit.zsh"

# Zsh Plugins
zinit light zsh-users/zsh-autosuggestions
zinit light zsh-users/zsh-syntax-highlighting

# Starship prompt
eval "$(starship init zsh)"
eval "$(starship completions zsh)"

# # init tmux
# if command -v tmux >/dev/null 2>&1; then
#   if [ -z "$TMUX" ]; then
#     tmux attach || tmux new
#   fi
# else
#   echo "⚠️ tmux is not installed. Please install it first (e.g., 'sudo pacman -S tmux' or 'sudo apt install tmux')."
# fi

# Key bindings for completion menu
zstyle ':completion:*' menu select
bindkey '^[[Z' reverse-menu-complete

# init nvm (node version manager)
export NVM_DIR="$([ -z "${XDG_CONFIG_HOME-}" ] && printf %s "${HOME}/.nvm" || printf %s "${XDG_CONFIG_HOME}/nvm")"
[ -s "$NVM_DIR/nvm.sh" ] && \. "$NVM_DIR/nvm.sh" # This loads nvm


# init config for mac os related
if [[ $(uname) == 'Darwin' ]]; then
  # init homebrew
  eval "$(/opt/homebrew/bin/brew shellenv)"
  export CPLUS_INCLUDE_PATH=/opt/homebrew/include

  # export related android path
  export ANDROID_HOME=/Users/$USER/Library/Android/sdk
  export PATH="$PATH:$ANDROID_HOME/tools:$ANDROID_HOME/platform-tools"

  export CPPFLAGS="-I/opt/homebrew/opt/openjdk@17/include"
  export PATH="/opt/homebrew/opt/openjdk@17/bin:$PATH"

  # gcloud cli
  export PATH="/opt/homebrew/share/google-cloud-sdk/bin:$PATH"

  # mysql cli
  export PATH="/opt/homebrew/opt/mysql-client/bin:$PATH"
else
  # Android Stuff on Linux (the SDK that android-emu installs)
  export ANDROID_HOME=$HOME/Android/Sdk
  export PATH=$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH
  # End
fi

export PATH=$PATH:~/.cargo/bin
export PATH=$PATH:~/.local/share/bob/nvim-bin

# GoLang Stuff
export GOPATH="$HOME/go"
export PATH="$PATH:$GOPATH/bin"
[[ -s "$HOME/.gvm/scripts/gvm" ]] && source "$HOME/.gvm/scripts/gvm"
unfunction cd 2>/dev/null   # drop GVM's cd wrapper (its _encode/_decode helpers are missing in Claude Code's shell snapshot); gvm use/list and go keep working

# pnpm
export PNPM_HOME="$HOME/.local/share/pnpm"
case ":$PATH:" in
  *":$PNPM_HOME:"*) ;;
  *) export PATH="$PNPM_HOME:$PATH" ;;
esac
# pnpm end

# Local Bin
export PATH="$HOME/.local/bin:$PATH"

# Added by Antigravity
export PATH="$HOME/.antigravity/antigravity/bin:$PATH"

# bun completions
[ -s "$HOME/.bun/_bun" ] && source "$HOME/.bun/_bun"

# bun
export BUN_INSTALL="$HOME/.bun"
export PATH="$BUN_INSTALL/bin:$PATH"

# Added by sonarqube-cli 
export PATH="$HOME/.local/share/sonarqube-cli/bin:$PATH"

# forge shims: heavy commands (installs, builds, tests) wait in the machine-wide forge queue.
# Keep this line last, so the shims come first in PATH.
export PATH="$HOME/.config/forge/shims:$PATH"
