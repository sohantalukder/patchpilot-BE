# Backup and restore-check job (ADR-0032). Ephemeral: runs once and exits.
# Tools: pg_dump/pg_restore 18 (same major as the server), age, rclone.
FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN apk add --no-cache postgresql18-client=18.7-r0 age=1.2.1-r15 rclone=1.72.1-r4 ca-certificates \
 && adduser -D -u 10001 backup
COPY --chmod=0555 backup.sh restore-check.sh dump-db.sh lib.sh /usr/local/bin/
COPY counts.sql security.sql /usr/local/share/patchpilot-backup/
USER 10001
WORKDIR /tmp
ENTRYPOINT ["/usr/local/bin/backup.sh"]
