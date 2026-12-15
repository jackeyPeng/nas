.PHONY: build build-all test lint lint-all shellcheck check-shell check-format verify-local fmt fmt-all clean dev install release help

# 项目变量
APP_NAME    := nas-panel
SRC_DIR     := web
BUILD_DIR   := build
INSTALL_DIR := /opt/nas
BIN_PATH    := $(INSTALL_DIR)/nas-panel

# Go 构建变量
GO           := go
GOFLAGS      := -trimpath
LDFLAGS      := -s -w
BUILD_TARGET := $(SRC_DIR)/main.go

# 支持的平台
PLATFORMS := linux/amd64 linux/arm64 linux/arm/v7

## help: 显示帮助信息
help:
	@echo "NAS 家用存储系统 - 构建工具"
	@echo ""
	@echo "用法: make [目标]"
	@echo ""
	@echo "开发:"
	@echo "  build       编译当前平台二进制文件"
	@echo "  build-all   交叉编译全部平台"
	@echo "  dev         本地开发运行"
	@echo "  test        运行测试"
	@echo "  lint        Go 代码检查 (golangci-lint)"
	@echo "  lint-all    Go + Shell 全面检查 (golangci-lint + shellcheck，严格)"
	@echo "  check-format gofmt 差异检查 (只读，不修改文件)"
	@echo "  check-shell  Shell 脚本检查 (严格要求 shellcheck 已安装)"
	@echo "  verify-local 本地基线门禁一键执行 (test+vet+build+架构边界+i18n+apt依赖)"
	@echo "  fmt         Go 格式化 (gofmt)"
	@echo "  fmt-all     Go + Shell + 前端全面格式化"
	@echo "  clean       清理构建产物"
	@echo ""
	@echo "部署:"
	@echo "  install     安装到系统 (需要 root)"
	@echo "  setup       一键部署全部服务 (需要 root)"
	@echo ""
	@echo "发布:"
	@echo "  release     构建发布版本 (交叉编译 + 打包)"
	@echo "  checksum    生成校验和"

## build: 编译当前平台
build:
	@echo "编译 $(APP_NAME)..."
	@mkdir -p $(BUILD_DIR)
	cd $(SRC_DIR) && $(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o ../$(BUILD_DIR)/$(APP_NAME) .

## build-all: 交叉编译全部平台
build-all:
	@echo "交叉编译全部平台..."
	@mkdir -p $(BUILD_DIR)
	@for platform in $(PLATFORMS); do \
		GOOS=$${platform%/*} GOARCH=$${platform#*/}; \
		if [ "$${GOARCH%%/*}" = "arm" ]; then \
			GOARM=$${GOARCH##*/} GOARCH=arm; \
		else \
			GOARM=; \
		fi; \
		output=$(BUILD_DIR)/$(APP_NAME)-$$GOOS-$$GOARCH; \
		if [ "$$GOARCH" = "arm" ]; then output=$(BUILD_DIR)/$(APP_NAME)-$$GOOS-armv$$GOARM; fi; \
		echo "  -> $$output"; \
		cd $(SRC_DIR) && GOOS=$$GOOS GOARCH=$$GOARCH GOARM=$$GOARM $(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o ../$$output . ; \
	done
	@echo "完成。产物在 $(BUILD_DIR)/"

## test: 运行测试
test:
	@echo "运行测试..."
	cd $(SRC_DIR) && $(GO) test ./... -v -count=1

## fmt: 格式化 Go 代码
fmt:
	@echo "格式化 Go 代码..."
	cd $(SRC_DIR) && $(GO) fmt ./...

## check-format: gofmt 差异检查（只读，不修改文件；非零退出表示存在未格式化文件）
check-format:
	@echo "检查 Go 格式化差异 (gofmt -l)..."
	@unformatted="$$(cd $(SRC_DIR) && gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "以下文件未通过 gofmt 格式化检查："; \
		echo "$$unformatted"; \
		echo "请运行 'make fmt' 后重新提交，本检查不会自动修改文件。"; \
		exit 1; \
	else \
		echo "  ✓ gofmt 无差异"; \
	fi

## fmt-all: 全面格式化 (Go + Shell + 前端)
fmt-all: fmt
	@echo "格式化 Shell 脚本 (shfmt)..."
	@if command -v shfmt > /dev/null 2>&1; then \
		shfmt -l -w scripts/*.sh; \
	else \
		echo "  shfmt 未安装，跳过 (go install mvdan.cc/sh/v3/cmd/shfmt@latest)"; \
	fi

## lint: Go 代码检查
lint:
	@echo "运行 Go 代码检查..."
	@if command -v golangci-lint > /dev/null 2>&1; then \
		cd $(SRC_DIR) && golangci-lint run ./... ; \
	else \
		echo "golangci-lint 未安装，使用 go vet 代替..."; \
		cd $(SRC_DIR) && $(GO) vet ./... ; \
	fi

## lint-all: Go + Shell 全面检查（严格：shellcheck 缺失视为失败，不静默跳过）
lint-all: lint check-shell
	@echo "apt 依赖静态断言检查 (attr/acl)..."
	@python3 scripts/check-apt-deps.py

## shellcheck: 仅检查 Shell 脚本（兼容旧目标名，等价于 check-shell）
shellcheck: check-shell

## check-shell: 严格要求 shellcheck 已安装，未安装直接失败（不静默跳过）
check-shell:
	@echo "Shell 脚本检查 (shellcheck)..."
	@if ! command -v shellcheck > /dev/null 2>&1; then \
		echo "错误: shellcheck 未安装，无法执行 Shell 脚本检查 (apt-get install shellcheck)"; \
		echo "本目标不允许在缺少 shellcheck 时静默跳过，请安装后重试。"; \
		exit 1; \
	fi
	shellcheck scripts/*.sh
	@echo "  ✓ Shell 检查通过"

## verify-local: 本地基线门禁一键执行（严格，任一步非零退出即中止）
## 对应 docs/engineering/TEST-GATES.md §1 的本地基线门禁清单。
## 只证明"编译通过、单元测试通过、依赖边界没被破坏"，不能替代 Debian 13 真机/
## Chrome/协议客户端/故障注入验证（见 docs/engineering/QUALITY-GATES-OPERATIONS.md）。
verify-local:
	@echo "===== [1/6] go test ./... ====="
	cd $(SRC_DIR) && $(GO) test ./... -count=1
	@echo "===== [2/6] go vet ./... ====="
	cd $(SRC_DIR) && $(GO) vet ./...
	@echo "===== [3/6] go build ./... ====="
	cd $(SRC_DIR) && $(GO) build ./...
	@echo "===== [4/6] 架构边界测试 (TestArchBoundaries) ====="
	cd $(SRC_DIR) && $(GO) test . -run ^TestArchBoundaries$$ -count=1
	@echo "===== [5/6] i18n 语言包一致性检查 ====="
	python3 scripts/check-i18n.py
	@echo "===== [6/6] apt 依赖静态断言检查 (attr/acl) ====="
	python3 scripts/check-apt-deps.py
	@echo ""
	@echo "verify-local 全部通过。"

## clean: 清理构建产物
clean:
	@echo "清理构建产物..."
	rm -rf $(BUILD_DIR)
	@echo "完成。"

## dev: 本地开发运行
dev:
	@echo "开发模式启动 (端口 8090)..."
	cd $(SRC_DIR) && $(GO) run .

## install: 安装到系统
install: build
	@echo "安装 $(APP_NAME) 到 $(INSTALL_DIR)..."
	@if [ "$$(id -u)" != "0" ]; then \
		echo "错误: 需要 root 权限 (sudo make install)"; \
		exit 1; \
	fi
	mkdir -p $(INSTALL_DIR)
	cp $(BUILD_DIR)/$(APP_NAME) $(BIN_PATH)
	chmod 755 $(BIN_PATH)
	@if [ -f configs/nas-panel.service ]; then \
		cp configs/nas-panel.service /etc/systemd/system/; \
		systemctl daemon-reload; \
		systemctl enable nas-panel; \
		echo "systemd 服务已注册。使用: systemctl start nas-panel"; \
	fi
	@echo "安装完成。"

## setup: 一键部署全部服务
setup:
	@echo "运行一键部署脚本..."
	@if [ "$$(id -u)" != "0" ]; then \
		echo "错误: 需要 root 权限"; \
		exit 1; \
	fi
	bash scripts/setup.sh

## release: 构建发布版本
release: clean build-all checksum
	@echo ""
	@echo "========================================"
	@echo "  发布版本构建完成！"
	@echo "  产物目录: $(BUILD_DIR)/"
	@echo "========================================"
	@ls -lh $(BUILD_DIR)/

## checksum: 生成校验和
checksum:
	@echo "生成校验和..."
	cd $(BUILD_DIR) && sha256sum $(APP_NAME)-* > checksums.txt
	@echo "  -> $(BUILD_DIR)/checksums.txt"
