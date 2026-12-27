// Scripts to start from. $1 is the container's ID and $2 its name; DRY_RUN is 1 when a
// script is only tried out.

export interface Template {
  name: string;
  text: string;
}

const HEAD = '#!/usr/bin/env bash\n# $1 = container ID, $2 = container name\n';

const web = (where: string, ask: string) => `${HEAD}# Healthy when its page answers. Asked from ${where}.
# Add a line for each container; the last one is for all others.
case "$2" in
  my-api) url="http://localhost:3000/health" ;;
  *)      url="http://localhost:8080/health" ;;
esac

code=$(${ask} || echo 000)
echo "$2 answered $code"
[[ $code == 2* ]]
`;

export const HEALTH: Template[] = [
  {
    name: 'Ask its page from inside the container',
    text: web('inside, so no port has to be open; needs curl in it', 'docker exec "$1" curl -s -o /dev/null -w "%{http_code}" "$url"'),
  },
  {
    name: 'Ask its page from Chowkidar',
    text: web('here, so its port must be published', 'curl -s -o /dev/null -w "%{http_code}" "$url"'),
  },
  {
    name: 'An empty one',
    text: `${HEAD}# End with 0 for healthy, anything else for unhealthy. The last line you print is shown.\necho "looks fine"\nexit 0\n`,
  },
];

export const FIX: Template[] = [
  { name: 'Restart it', text: `${HEAD}set -e\n[[ $DRY_RUN == 1 ]] && { echo "Would restart $2"; exit 0; }\n\ndocker restart "$1"\n` },
  {
    name: 'Restart it and wait until it’s healthy',
    text: `${HEAD}set -e
[[ $DRY_RUN == 1 ]] && { echo "Would restart $2 and wait up to 30 seconds"; exit 0; }

docker restart "$1"
for _ in {1..30}; do
  state=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}healthy{{end}}' "$1")
  [[ $state == healthy ]] && { echo "$2 is healthy"; exit 0; }
  sleep 1
done
echo "$2 isn't healthy after 30 seconds"
exit 1
`,
  },
  {
    name: 'Tell a webhook, then restart it',
    text: `${HEAD}set -e
hook="https://hooks.example.com/your-webhook"
[[ $DRY_RUN == 1 ]] && { echo "Would tell $hook and restart $2"; exit 0; }

curl -sf -X POST "$hook" -H 'Content-Type: application/json' -d "{\\"text\\": \\"Restarting $2\\"}"
docker restart "$1"
`,
  },
  {
    name: 'Only look around',
    text: `${HEAD}# Changes nothing.\ndocker inspect -f '{{.Name}} is {{.State.Status}}' "$1"\ndocker ps --format 'table {{.Names}}\\t{{.Status}}\\t{{.Image}}'\n`,
  },
];

export const OWN: Template[] = [
  {
    name: 'Disk space',
    text: '#!/usr/bin/env bash\n# Healthy while the disk is less than 85% full.\nused=$(df --output=pcent / | tail -1 | tr -dc 0-9)\necho "disk ${used}% full"\n[ "$used" -lt 85 ]\n',
  },
  {
    name: 'A file was written today',
    text: '#!/usr/bin/env bash\n# Healthy when the newest backup is less than a day old.\nnewest=$(find /config/backups -type f -mtime -1 | wc -l)\necho "$newest files since yesterday"\n[ "$newest" -gt 0 ]\n',
  },
  {
    name: 'An empty one',
    text: '#!/usr/bin/env bash\n# End with 0 for healthy. The last line you print is shown on the dashboard.\necho "looks fine"\n',
  },
];
