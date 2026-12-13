#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Downloads the pinned Minecraft server JAR for the walking skeleton test
# (build tag minecraft) into the given directory, unless it is there
# already, and checks its SHA-1 from Mojang's version manifest. A failed
# download is tried once more. Prints the path of the JAR.
#
# MINECRAFT_VERSION picks one of the pinned versions: the current one by
# default, 1.21.5 (first with SNBT text components) and 1.7.10 (Java 8),
# for the tellraw check of the nightly run (#235).
#
# Running the server means accepting the Minecraft EULA
# (https://aka.ms/MinecraftEULA); set MINECRAFT_ACCEPT_EULA=true to do so.
# The test writes eula=true only then.
set -eu
if [ "${MINECRAFT_ACCEPT_EULA:-}" != true ]; then
  echo "The Minecraft test server needs the Minecraft EULA (https://aka.ms/MinecraftEULA)." >&2
  echo "Read it and set MINECRAFT_ACCEPT_EULA=true to accept it." >&2
  exit 1
fi
VERSION=${MINECRAFT_VERSION:-26.3}
case $VERSION in
26.3) SHA1=33680f5f2ac32864d6d7cf5e56a705fdb3e05f4c ;;
1.21.5) SHA1=e6ec2f64e6080b9b5d9b471b291c33cc7f509733 ;;
1.7.10) SHA1=952438ac4e01b4d115c5fc38f891710c4941df29 ;;
*)
  echo "no pinned server JAR for Minecraft $VERSION" >&2
  exit 1
  ;;
esac
URL=https://piston-data.mojang.com/v1/objects/$SHA1/server.jar

dir=${1:?usage: minecraft-server.sh DIR}
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)
jar=$dir/minecraft-server-$VERSION.jar
ok() { [ -f "$jar" ] && echo "$SHA1  $jar" | sha1sum -c --status; }
for attempt in 1 2; do
  ok && break
  rm -f "$jar"
  curl -fsSL --max-time 300 -o "$jar.part" "$URL" && mv "$jar.part" "$jar" ||
    echo "download attempt $attempt failed" >&2
done
if ! ok; then
  echo "no valid server JAR for Minecraft $VERSION" >&2
  exit 1
fi
echo "$jar"
