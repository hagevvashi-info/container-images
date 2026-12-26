# cucumber-ansible：cucumber-js のステップから ansible-playbook を呼ぶシナリオと、リポジトリの静的な確かめを流すための道具のイメージ。
# 入れるのは道具だけ（Node.js・cucumber-js・Python・Ansible・ansible-lint・Go・kustomize・ssh・git）。シナリオ・playbook・秘密は入れない。
# 版はすべて固定する：基のイメージと Go のイメージは digest（amd64 と arm64 を含む索引）、Node.js と kustomize は tool-versions.env、
# npm は package-lock.json、pip は requirements.txt。
# Go は公式の golang のイメージから写す（Go 1.27.1、Debian trixie）
FROM golang:1.27.1-trixie@sha256:8f58fd67ea075142d947a60e0caa4317746a55118d312f027793d382c7741734 AS go

FROM node:24-trixie-slim@sha256:dba4ec110a0d6a2f5c030319586a231e634325e344b80577e25f9cbf303aa6f7

RUN apt-get update \
 && apt-get install -y --no-install-recommends python3 python3-venv openssh-client git ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/cucumber-ansible
# 版の一覧と、それを読んで入れるスクリプト（イメージを使えない場所でも、同じスクリプトで同じ版を入れる）
COPY tool-versions.env install-tools.sh requirements.txt ./
# Node.js は基のイメージのもの。tool-versions.env の版と違えば、ここで止まる
RUN . ./tool-versions.env \
 && test "$(node --version)" = "v${NODE_VERSION}" \
 || { echo "基のイメージの Node.js（$(node --version)）が tool-versions.env（v${NODE_VERSION}）と違う" >&2; exit 1; }
RUN ./install-tools.sh /opt/cucumber-ansible/tools kustomize python
COPY --from=go /usr/local/go /usr/local/go
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY list-scenarios.mjs ./
COPY bin/ /usr/local/bin/

# GOTOOLCHAIN=local：使う側の go.mod がこのイメージより新しい Go を求めたら、実行のたびに取りに行かず止める（イメージを上げる合図）
ENV CUCUMBER_ANSIBLE_HOME=/opt/cucumber-ansible \
    GOTOOLCHAIN=local \
    PATH=/opt/cucumber-ansible/tools/bin:/opt/cucumber-ansible/tools/venv/bin:/opt/cucumber-ansible/node_modules/.bin:/usr/local/go/bin:${PATH}
RUN go version && kustomize version && ansible-lint --version
USER node
WORKDIR /home/node
