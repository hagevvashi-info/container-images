# cucumber-ansible：cucumber-js のステップから ansible-playbook を呼ぶシナリオを流すための道具のイメージ。
# 入れるのは道具だけ（Node.js・cucumber-js・Python・Ansible・ssh・git）。シナリオ・playbook・秘密は入れない。
# 版はすべて固定する：基のイメージは digest（amd64 と arm64 を含む索引）、npm は package-lock.json、pip は requirements.txt。
FROM node:24-trixie-slim@sha256:dba4ec110a0d6a2f5c030319586a231e634325e344b80577e25f9cbf303aa6f7

RUN apt-get update \
 && apt-get install -y --no-install-recommends python3 python3-venv openssh-client git ca-certificates \
 && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/cucumber-ansible
COPY requirements.txt ./
RUN python3 -m venv venv \
 && venv/bin/pip install --no-cache-dir -r requirements.txt
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY list-scenarios.mjs ./
COPY bin/ /usr/local/bin/

ENV CUCUMBER_ANSIBLE_HOME=/opt/cucumber-ansible \
    PATH=/opt/cucumber-ansible/venv/bin:/opt/cucumber-ansible/node_modules/.bin:${PATH}
USER node
WORKDIR /home/node
