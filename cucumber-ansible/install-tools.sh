#!/usr/bin/env bash
# このイメージと同じ版の道具を、指定した場所に入れる。版は同じディレクトリの tool-versions.env と requirements.txt から読む。
# イメージを作るとき（Dockerfile）と、イメージを使えない場所（コンテナを動かせない作業環境など）の両方で使う。
#
#   install-tools.sh <入れる場所> <道具>...
#     道具：node（Node.js）・kustomize・python（requirements.txt の Ansible と ansible-lint を <入れる場所>/venv に入れる）
#
# 入れるのは <入れる場所> の下だけ。PATH・シェルの設定・ほかの場所の道具には触らない。使う側は <入れる場所>/bin を PATH に足す。
# 取ってきたファイルは tool-versions.env の SHA-256 と照合してから展開する（合わなければ何も入れずに止まる）。
# 最後に、入れた道具がこの機械で動いて決めた版を名乗るかを確かめる（動かない・版が違えば 1 で終わる）。
# 何度流しても同じ結果になる（入っている版は入れ直さない）。macOS 標準の bash 3.2 でも動く。
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "使い方: install-tools.sh <入れる場所> <道具>...（道具：node・kustomize・python）" >&2
  exit 2
fi
dest="$1"
shift

src="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=tool-versions.env
. "${src}/tool-versions.env"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "この OS には入れない: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) node_cpu=arm64; go_cpu=arm64 ;;
  x86_64 | amd64) node_cpu=x64; go_cpu=amd64 ;;
  *) echo "この CPU には入れない: $(uname -m)" >&2; exit 1 ;;
esac

# tool-versions.env の「名前_SHA256_<OS>_<CPU>」の値
sha_of_entry() { # $1=変数の名前
  eval "printf '%s' \"\${$1:-}\""
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

# 取ってきて、SHA-256 を照合する。合わなければ止まる
fetch() { # $1=URL $2=期待する SHA-256 $3=置く先
  local got
  if [ -z "$2" ]; then
    echo "tool-versions.env に SHA-256 がない: $1" >&2
    exit 1
  fi
  curl -fsSL --retry 3 -o "$3" "$1"
  got="$(sha256_of "$3")"
  if [ "${got}" != "$2" ]; then
    echo "SHA-256 が合わない: $1（期待 $2、実際 ${got}）。何も入れずに止める" >&2
    exit 1
  fi
}

# 入れたものが動いて、決めた版を名乗るか（動かない・版が違えば 1 で終わる）
check_version() { # $1=名前 $2=期待する版の表示 $3...=版を出す命令
  local name="$1" want="$2" got
  shift 2
  got="$("$@" 2>&1)" || got="動かない（${got}）"
  if [ "${got}" != "${want}" ]; then
    echo "入れた ${name} が決めた版で動かない: ${got}（期待 ${want}）" >&2
    exit 1
  fi
  echo "${name}: ${got}"
}

install_node() {
  local name="node-v${NODE_VERSION}-${os}-${node_cpu}" b
  if [ -x "${dest}/${name}/bin/node" ]; then
    echo "Node.js ${NODE_VERSION} は入っている（${dest}/${name}）"
  else
    fetch "https://nodejs.org/dist/v${NODE_VERSION}/${name}.tar.gz" "$(sha_of_entry "NODE_SHA256_${os}_${node_cpu}")" "${work}/node.tar.gz"
    tar -xzf "${work}/node.tar.gz" -C "${work}"
    mkdir -p "${dest}"
    rm -rf "${dest:?}/${name}"
    mv "${work}/${name}" "${dest}/${name}"
    echo "Node.js ${NODE_VERSION} を入れた（${dest}/${name}）"
  fi
  mkdir -p "${dest}/bin"
  for b in node npm npx; do
    ln -sfn "../${name}/bin/${b}" "${dest}/bin/${b}"
  done
  check_version node "v${NODE_VERSION}" "${dest}/bin/node" --version
}

install_kustomize() {
  local bin="${dest}/kustomize-${KUSTOMIZE_VERSION}" asset
  if [ -x "${bin}" ]; then
    echo "kustomize ${KUSTOMIZE_VERSION} は入っている（${bin}）"
  else
    asset="kustomize_v${KUSTOMIZE_VERSION}_${os}_${go_cpu}.tar.gz"
    fetch "https://github.com/kubernetes-sigs/kustomize/releases/download/kustomize%2Fv${KUSTOMIZE_VERSION}/${asset}" \
      "$(sha_of_entry "KUSTOMIZE_SHA256_${os}_${go_cpu}")" "${work}/kustomize.tar.gz"
    tar -xzf "${work}/kustomize.tar.gz" -C "${work}"
    mkdir -p "${dest}"
    install -m 0755 "${work}/kustomize" "${bin}"
    echo "kustomize ${KUSTOMIZE_VERSION} を入れた（${bin}）"
  fi
  mkdir -p "${dest}/bin"
  ln -sfn "../kustomize-${KUSTOMIZE_VERSION}" "${dest}/bin/kustomize"
  check_version kustomize "v${KUSTOMIZE_VERSION}" "${dest}/bin/kustomize" version
}

install_python() {
  local venv="${dest}/venv" b want_ansible want_lint
  want_ansible="$(sed -n 's/^ansible-core==//p' "${src}/requirements.txt")"
  want_lint="$(sed -n 's/^ansible-lint==//p' "${src}/requirements.txt")"
  if [ ! -x "${venv}/bin/python3" ]; then
    python3 -m venv "${venv}"
  fi
  # requirements.txt はすべての依存を == で固定している。--no-deps で、そこに無いものを入れない
  "${venv}/bin/pip" install --quiet --disable-pip-version-check --no-cache-dir --no-deps -r "${src}/requirements.txt"
  mkdir -p "${dest}/bin"
  for b in ansible ansible-playbook ansible-galaxy ansible-inventory ansible-lint; do
    ln -sfn "../venv/bin/${b}" "${dest}/bin/${b}"
  done
  check_version ansible-core "${want_ansible}" "${venv}/bin/python3" -c 'import ansible.release; print(ansible.release.__version__)'
  check_version ansible-lint "${want_lint}" "${venv}/bin/python3" -c 'from importlib.metadata import version; print(version("ansible-lint"))'
}

for tool in "$@"; do
  case "${tool}" in
    node) install_node ;;
    kustomize) install_kustomize ;;
    python) install_python ;;
    *) echo "知らない道具: ${tool}（node・kustomize・python）" >&2; exit 2 ;;
  esac
done
