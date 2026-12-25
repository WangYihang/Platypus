#!/bin/sh
DELETE=no # yes to delete, no to show only / yes 才会删除，no 只显示
DAYS=7    # containers stopped, and build cache unused, for this many days / 容器停止、构建缓存未使用的天数
set -eu

if ! docker info >/dev/null 2>&1; then
	echo "Docker is not here, does not run, or this user may not use it." >&2
	exit 1
fi

before=$(($(date +%s) - DAYS * 86400))
old='' used=''
for id in $(docker ps -aq --no-trunc); do
	state=$(docker inspect -f '{{.State.Status}} {{.State.FinishedAt}} {{.Image}}' "$id" 2>/dev/null) || continue
	image=${state##* }
	ended=${state#* }
	ended=$(echo "${ended%% *}" | cut -c 1-19 | tr T ' ')
	case $state in
	exited*) if [ "$(date -u -d "$ended" +%s)" -lt "$before" ]; then old="$old $id" && continue; fi ;;
	esac
	used="$used $image"
done
images=''
for id in $(docker images -q --no-trunc -f dangling=true | sort -u); do
	case $used in *"$id"*) ;; *) images="$images $id" ;; esac
done

echo "With a container goes what it wrote outside its volumes."
echo "Containers that stopped more than $DAYS days ago:"
for id in $old; do docker inspect -f '  {{.Name}}  ({{.Config.Image}})' "$id"; done
echo "Images without a name that no other container uses:"
for id in $images; do echo "  $id"; done
echo "What Docker takes now:"
docker system df

if [ "$DELETE" != yes ]; then
	echo "Nothing was deleted. With DELETE=yes these containers and images go, and build cache unused for $DAYS days."
	echo "Volumes, networks and images with a name always stay."
	exit 0
fi
# shellcheck disable=SC2086 # several ids
[ -z "$old" ] || docker rm $old
# shellcheck disable=SC2086
[ -z "$images" ] || docker rmi $images
docker builder prune -f --filter "until=$((DAYS * 24))h" | tail -n 1
echo "Deleted."
