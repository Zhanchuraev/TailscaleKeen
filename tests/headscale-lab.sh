#!/bin/bash
# Tested with Headscale 0.30.0-beta.1 and Tailscale 1.106.6 on disposable Linux.
# From the repository root, build net.test as described in docs/audit-158.md.
set -euo pipefail
if [[ "$#" = 1 && "$1" = --isolated ]]; then
 test "$EUID" = 0
 test -x ./net.test
 exec timeout -k 4 115 nice -n 10 unshare -nmfp --mount-proc --propagation private /usr/bin/env -i PATH=/usr/sbin:/usr/bin:/bin /bin/bash "$0" --inside
fi
[[ "$#" = 1 && "$1" = --inside && "$$" = 1 ]] || { echo "Use --isolated on a disposable Linux host." >&2; exit 2; }
umask 077
export PATH=/usr/sbin:/usr/bin:/bin
test $$ = 1
test "$(ip -o link show |wc -l)" = 1
test "$(ip -o link show|awk '{print $2}')" = "lo:"
ip link set lo up
mount -t tmpfs -o size=96M,mode=755 tmpfs /run
mkdir /run/netns /run/task
mount -t tmpfs -o size=4M tmpfs /etc/headscale
mount -t tmpfs -o size=32M tmpfs /var/lib/headscale
mount -t tmpfs -o size=32M tmpfs /var/lib/tailscale
runner=$PWD/net.test
test -x "$runner"
test "$(readlink -f /var/run)" = /run
mkdir /run/tailscale
cd /run/task
export TMPDIR=$PWD
export HOME=$PWD GOMAXPROCS=2 GOMEMLIMIT=64MiB
printf '127.0.0.1 localhost\n172.24.0.1 coord.lab.test\n' >hosts
mount --bind "$PWD/hosts" /etc/hosts
sysctl -qw net.ipv4.ip_forward=1
ip addr add 172.24.0.1/32 dev lo
for n in 1 2 3 4; do
 ip netns add t$n
 ip link add port$n type veth peer name eth0 netns t$n
 ip addr add 172.24.$n.1/24 dev port$n
 ip link set port$n up
 ip -n t$n link set lo up
 ip -n t$n link set eth0 up
 ip -n t$n addr add 172.24.$n.2/24 dev eth0
 ip -n t$n route add default via 172.24.$n.1
 ip netns exec t$n sysctl -qw net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1
done
# Only the two test endpoints are denied a direct UDP path.
iptables -I FORWARD -i port2 -o port3 -p udp -j DROP
iptables -I FORWARD -i port3 -o port2 -p udp -j DROP
openssl req -x509 -sha256 -newkey rsa:2048 -nodes -days 1 -subj '/CN=coord.lab.test' -addext "subjectAltName=DNS:coord.lab.test" -keyout tls.key -out tls.crt 2>/dev/null
export SSL_CERT_FILE="$PWD/tls.crt"
headscale generate config >generated.yaml
python3 - <<'PY'
import os,yaml,json
d=yaml.safe_load(open('generated.yaml'))
p=os.getcwd()+'/'
d.update(server_url='https://coord.lab.test:8443',listen_addr='172.24.0.1:8443',metrics_listen_addr='127.0.0.1:9090',check_updates=False,unix_socket=p+'hs.sock')
d['policy'].update(mode='file',path=p+'rules.json')
json.dump(dict(grants=[dict(src=['*'],dst=['*'],ip=['*']),dict(src=['*'],dst=['100.64.0.1'],app={'tailscale.com/cap/relay':[]})]),open('rules.json','w'))
d['derp'].update(urls=[],paths=[])
d['derp']['server'].update(enabled=True,region_id=981,region_code='lab',region_name='Lab',stun_listen_addr='172.24.0.1:3478',private_key_path=p+'derp.key',ipv4='172.24.0.1',verify_clients=False)
d['tls'].update(cert_path=p+'tls.crt',key_path=p+'tls.key')
d['dns'].update(magic_dns=False,override_local_dns=False,base_domain='lab.invalid')
d['auto_update']['check_client_versions']=False
d['database']['sqlite']['path']=p+'data.sqlite'
d['noise']['private_key_path']=p+'noise.key'
yaml.safe_dump(d,open('config.yaml','w'))
PY
hs(){ headscale --config "$PWD/config.yaml" "$@"; }
ns(){ local idx=$1;shift;ip netns exec t"$idx" "$@"; }
ts(){ local idx=$1;shift; ns "$idx" tailscale --socket="$PWD/s$idx.sock" "$@"; }
fail(){ echo "FAIL at line $1" >&2; exit 1; }
trap 'fail "$LINENO"' ERR
hs check config "$PWD/config.yaml" >hs.log 2>&1
hs serve >>hs.log 2>&1 &
for i in $(seq 1 50);do if [ -S hs.sock ] && hs debug health >/dev/null 2>&1; then break;fi;sleep .1;done
test -S hs.sock
hs users create lab > /dev/null 2>>hs.log
hs auth keys create lab --reusable --expiry 10m -o json 2>>hs.log|jq -er .key >join
echo 'Controller isolated, clean database'
ip link add labnet type bridge
ip link set labnet up
for n in 3 4;do
 ip link add site$n type veth peer name lan netns t$n
 ip link set site$n master labnet
 ip link set site$n up
 ip -n t$n addr add 10.96.5.$n/24 dev lan
 ip -n t$n link set lan up
done
ip netns add t5
ip link add site5 type veth peer name lan netns t5
ip link set site5 master labnet
ip link set site5 up
ip -n t5 addr add 10.96.5.9/24 dev lan
ip -n t5 link set lan up
ip -n t5 link set lo up
for n in 1 2 3 4;do
 mkdir "state$n"
 ns "$n" tailscaled --socket="$PWD/s$n.sock" --tun=opkgtun0 --port=41641 --state="$PWD/state$n/data" --statedir="$PWD/state$n" --no-logs-no-support >c$n.log 2>&1 &
 for i in $(seq 1 30);do [ -S s$n.sock ] && break;sleep .1;done
 opt=()
 if [ "$n" = 2 ];then opt+=(--accept-routes=true);fi
 if [ "$n" -gt 2 ];then opt+=(--advertise-routes=10.96.5.0/24 --advertise-exit-node);fi
 timeout 12 ip netns exec t$n tailscale --socket="$PWD/s$n.sock" up --login-server=https://coord.lab.test:8443 --auth-key="file:$PWD/join" --hostname=node$n --accept-dns=false "${opt[@]}" >>c$n.log 2>&1
 addr=$(ts $n ip -4)
 echo "$n ready $addr"
 test "$addr" = 100.64.0.$n
 if [ "$n" -gt 2 ]; then hs nodes routes set "$addr" '10.96.5.0/24,exit' >/dev/null 2>>hs.log;fi
done

stage(){
 local n=$1 name=$2
 ln -sfn "$PWD/s$n.sock" /run/tailscale/tailscaled.sock
 echo "Panel stage $name"
 ns "$n" env TSK_LAB_STAGE="$name" "$runner" -test.run '^TestIsolatedHeadscale$' -test.v -test.timeout=29s
}
sleep 1
stage 1 start
for i in $(seq 1 9);do
 ts 2 ping --timeout=800ms --c=1 100.64.0.3 >ping.log 2>/dev/null || :
 grep -q 'via peer-relay' ping.log && break
 sleep .4
done
grep 'via peer-relay' ping.log
ns 3 iperf3 -s -1 -B 100.64.0.3 >iperf.log 2>&1 &
sleep .25
ns 2 iperf3 -c 100.64.0.3 -b 6M -t 3 -J |jq -e '.end.sum_received.bytes|select(.>1200000)'
stage 1 traffic
stage 1 stop
iptables -D FORWARD -i port2 -o port3 -p udp -j DROP
iptables -D FORWARD -i port3 -o port2 -p udp -j DROP
ts 2 ping --timeout=2s --c=3 100.64.0.3 || :
ts 2 ping --timeout=2s --c=3 100.64.0.4 || :
# Verify both real exit paths using a synthetic WAN destination and a local echo service.
ip address add 198.51.100.77/32 dev lo
iptables -I INPUT -i port2 -d 198.51.100.77 -j REJECT
python3 -u - <<'PY' >wan.log 2>&1 &
from http.server import BaseHTTPRequestHandler,HTTPServer
class Handler(BaseHTTPRequestHandler):
 def do_GET(self):
  self.send_response(200)
  self.end_headers()
  self.wfile.write(self.client_address[0].encode())
HTTPServer(('198.51.100.77',8888),Handler).serve_forever()
PY
wan(){ ns 2 curl -q --noproxy '*' -fsS --max-time 2 http://198.51.100.77:8888/; }
block(){ iptables -I INPUT -i port$1 -d 198.51.100.77 -j REJECT; }
unblock(){ iptables -D INPUT -i port$1 -d 198.51.100.77 -j REJECT; }
ts 2 set --exit-node=100.64.0.3
sleep 1
waitwan(){ for i in 1 2 3 4; do if [[ "$(wan 2>/dev/null)" = "172.24.$1.2" ]];then return 0;fi; sleep .4; done; return 1; }
waitwan 3
block 3
stage 2 switch
waitwan 4
ts 2 set --exit-node=100.64.0.3
block 4
sleep 1
stage 2 rollback
unblock 3
unblock 4
waitwan 3
ts 2 set --exit-node=
sleep 1
stage 2 ha-before
# Disconnect only the lab primary and wait for the real Headscale route election.
started=$SECONDS
ts 3 down
for i in $(seq 1 50);do
 if ts 2 status --json|jq -e '.Peer[]|select(.HostName=="node4")|.PrimaryRoutes[]?|select(.=="10.96.5.0/24")' >/dev/null;then break;fi
 sleep 1
done
stage 2 ha-after
echo "HA observed after $((SECONDS-started))s"
echo ISOLATED_OK
