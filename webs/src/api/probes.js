import useSWR from 'swr';
import request from './request';

const url = '/v1/settings/probes';
export function useProbes() {
  return useSWR(url, async () => (await request({ url, method: 'get' })).data, { refreshInterval: 5000 });
}
export async function changeProbe(data) {
  return (await request({ url, method: 'post', data })).data;
}
