// Bounded synthetic loopback relay; no platform login or business endpoints.
import http from 'k6/http'
import {check,sleep} from 'k6'
const base=__ENV.TESTCENTER_CAPTURE_SOAK_FIXTURE_URL || ''
if(!/^http:\/\/127\.0\.0\.1:[0-9]+$/.test(base) || /:(5173|8080|8081)$/.test(base))throw new Error('Only a dedicated synthetic loopback fixture is allowed')
export const options={scenarios:{sustained:{executor:'constant-vus',vus:2,duration:'60s',gracefulStop:'5s'}},maxRedirects:0,thresholds:{checks:['rate==1'],http_req_failed:['rate==0']}}
export default function(){
 const result=http.get(base+'/capture-soak-fixture/probe',{timeout:'10s'})
 check(result,{'synthetic proxied body verified':value=>value.status===204})
 sleep(1)
}
