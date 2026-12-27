import useSWR from 'swr';
import request from './request';

const url = '/v1/settings/profile-clients';
export function useProfileClients() {
  return useSWR(url, async () => (await request({ url, method: 'get' })).data);
}
export function saveProfileClients(data) {
  return request({ url, method: 'post', data });
}
