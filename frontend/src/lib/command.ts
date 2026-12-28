import type { AccessMode } from '@/api/types'

/** The commands that the page asks people to paste into a terminal on a VM. */

/** Goes to the folder of MyVM, wherever it was installed. Docker knows it from the agent, which runs on every VM. */
const folder = `d=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' myvm-agent) && cd "$d" &&`
const hub = (what: string) => `docker exec -it myvm-backend myvm ${what}`

export const command = {
  mode: (mode: AccessMode) => `${folder}\nsed -i 's/^MYVM_MODE=.*/MYVM_MODE=${mode}/' .env &&\ndocker compose up -d`,
  newQr: 'docker exec -it myvm-agent agent new-qr',
  update: `${folder}\ndocker compose pull &&\ndocker compose up -d`,
  start: `${folder}\ndocker compose up -d`,
  list: 'docker ps -a --filter name=myvm',
  restartAgent: 'docker restart myvm-agent',
  agentLog: 'docker logs --tail 20 myvm-agent',
  password: hub('reset-password'),
  username: hub('reset-username'),
  authenticator: hub('reset-authenticator'),
  unban: hub('unban all'),
  backup: `${folder}\n(umask 077 && docker exec myvm-db pg_dump -U myvm --clean --if-exists myvm > ~/myvm.sql) &&\ncp .env ~/myvm.env && ls -lh ~/myvm.sql ~/myvm.env`,
  revoke: (vm: string) => hub(`agent revoke ${vm}`),
  removeAgent: 'docker rm -f myvm-agent myvm-docker-proxy',
}

/** For a user who may not use Docker: the same command with sudo where it is needed. */
export const withSudo = (text: string) => text.replace(/(^|&& |\$\()(docker|sed) /gm, '$1sudo $2 ')
