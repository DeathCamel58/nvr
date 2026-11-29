#!/usr/bin/env bash
# Сборка release-APK в контейнере.
#
# Зачем контейнер. На сервере нет JDK и Android SDK, а ставить их рядом с
# NVR незачем: сборка нужна редко, а образ reactnativecommunity/react-native-android
# уже содержит нужные версии Gradle, NDK и build-tools.
#
# Что делает скрипт:
#   - монтирует каталог проекта и постоянный кэш Gradle (иначе каждая
#     сборка заново скачивает Gradle и зависимости — это десятки минут);
#   - подключает init-скрипт, который убирает репозиторий снапшотов
#     Sonatype: React Native добавляет его первым, и на серверах без
#     доступа к нему сборка падает на таймаутах;
#   - собирает release-вариант (подписан debug-ключом — внутренняя сборка).
#
# Результат: android/app/build/outputs/apk/release/app-release.apk
set -euo pipefail

cd "$(dirname "$0")"

# В образе GRADLE_USER_HOME=/opt/gradle-home (не /root/.gradle!), поэтому
# кэш и init-скрипт монтируем именно туда.
GRADLE_HOME=/opt/gradle-home

docker run --rm \
    -v "$PWD:/app" \
    -v nvr_mobile_gradle:$GRADLE_HOME \
    -v nvr_mobile_android:/opt/android \
    -v "$PWD/android/init-disable-sonatype.gradle:$GRADLE_HOME/init.d/50-disable-sonatype.gradle:ro" \
    -w /app \
    reactnativecommunity/react-native-android:latest \
    bash -lc "cd android && ./gradlew assembleRelease --console=plain"
