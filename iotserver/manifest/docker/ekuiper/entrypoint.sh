#!/bin/sh
# 把镜像内置的 Kafka / InfluxDB 插件同步到 eKuiper 的持久化插件目录。
#
# 插件同步是尽力而为，不能阻塞引擎启动：
# - 只读挂载或非 root 运行时只打印告警，继续启动 kuiperd；
# - 同名插件已存在时不覆盖，保留用户通过 eKuiper Manager 安装的版本；
# - 同一插件的其他版本 .so 不静默删除，而是移到 .conflicts/ 备份。旧版本
#   （例如升级前的 kafka@2.4.2.so）与新运行时的 Go plugin ABI 不兼容，留在
#   插件目录会和内置版本一起被扫描，所以移出加载路径，但保留文件可回滚。
set -e

PLUGIN_DIR=/kuiper/plugins/sinks
CONF_DIR=/kuiper/etc/sinks
CONFLICT_DIR="$PLUGIN_DIR/.conflicts"

mkdir -p "$PLUGIN_DIR" "$CONF_DIR" 2>/dev/null || true

move_conflict() {
    src=$1
    mkdir -p "$CONFLICT_DIR" 2>/dev/null || {
        echo "iotserver-ekuiper: cannot create $CONFLICT_DIR; leaving $src in place" >&2
        return 0
    }
    if mv -f "$src" "$CONFLICT_DIR/$(basename "$src")" 2>/dev/null; then
        echo "iotserver-ekuiper: moved conflicting plugin $(basename "$src") to $CONFLICT_DIR" >&2
    else
        echo "iotserver-ekuiper: cannot move conflicting plugin $src; leaving it in place" >&2
    fi
}

for f in /opt/kuiper-plugins/*.so; do
    [ -e "$f" ] || continue
    name=$(basename "$f")
    base=${name%@*}
    for old in "$PLUGIN_DIR/$base"@*.so; do
        [ -e "$old" ] || continue
        if [ "$(basename "$old")" != "$name" ]; then
            move_conflict "$old"
        fi
    done
    # Never overwrite a same-name plugin the user already installed.
    if [ -e "$PLUGIN_DIR/$name" ]; then
        :
    elif cp -f "$f" "$PLUGIN_DIR/" 2>/dev/null; then
        :
    else
        echo "iotserver-ekuiper: cannot install $name (read-only plugins dir?); keeping existing plugins" >&2
    fi
done
for f in /opt/kuiper-plugins/*.json; do
    [ -e "$f" ] || continue
    name=$(basename "$f")
    if [ -e "$CONF_DIR/$name" ]; then
        :
    elif cp -f "$f" "$CONF_DIR/" 2>/dev/null; then
        :
    else
        echo "iotserver-ekuiper: cannot install metadata $name (read-only etc dir?)" >&2
    fi
done

exec /usr/bin/docker-entrypoint.sh "$@"
