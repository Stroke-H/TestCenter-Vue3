// Synthetic loopback fixture only. Never point this at TestCenter's live API.
import http from 'k6/http'
import { check } from 'k6'
const base=__ENV.TESTCENTER_CAPTURE_FIXTURE_URL || ''
const sessions=JSON.parse(__ENV.TESTCENTER_CAPTURE_FIXTURE_SESSIONS || '[]')
if(!/^http:\/\/127\.0\.0\.1:[0-9]+$/.test(base) || sessions.length!==2 || sessions.some(s=>!/^capture-test-[a-f0-9-]+$/.test(s.owner) || !/^[a-f0-9-]{36}$/.test(s.id) || !Number.isInteger(s.total) || s.total<1 || s.total>5000))throw new Error('Only generated synthetic loopback fixtures are allowed')
export const options={scenarios:{paging:{executor:'shared-iterations',vus:6,iterations:120,maxDuration:'30s'}},maxRedirects:0,thresholds:{checks:['rate==1'],http_req_failed:['rate==0']}}
http.setResponseCallback(http.expectedStatuses(200,404))
export default function(){
 const index=__VU%2,session=sessions[index],other=sessions[1-index]
 const page=1+(__ITER%Math.ceil(session.total/50))
 const response=http.get(`${base}/fixture/${session.id}?page=${page}`,{headers:{'X-Fixture-Owner':session.owner},timeout:'5s',tags:{name:'owned-paging'}})
 let data;try{data=response.json()}catch{data={}}
 check(response,{'owned page is bounded and complete':r=>r.status===200 && data.total===session.total && Array.isArray(data.items) && data.items.length===Math.min(50,session.total-(page-1)*50) && r.body.length<=50*8192+1024,'no lazy detail in page':r=>!r.body.includes('SYNTHETIC_PRIVATE_DETAIL')})
 const denied=http.get(`${base}/fixture/${session.id}`,{headers:{'X-Fixture-Owner':other.owner},timeout:'5s',tags:{name:'cross-owner-denied'}})
 check(denied,{'cross owner has no data':r=>r.status===404 && !r.body.includes('items')})
}
