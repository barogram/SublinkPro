import request from './request';

export const getServiceCatalog = () => request({ url: '/v1/node-check/catalog', method: 'get' });

export const getServiceCatalogVersions = () => request({ url: '/v1/node-check/catalog/versions', method: 'get' });

export const getServiceCatalogVersion = (version) => request({ url: `/v1/node-check/catalog/version/${version}`, method: 'get' });

export const saveServiceCatalogPolicy = (policy) => request({ url: '/v1/node-check/catalog/policy', method: 'put', data: policy });

export const previewServiceCatalog = (policy) => request({ url: '/v1/node-check/catalog/preview', method: 'post', data: { policy } });

export const publishServiceCatalog = (policy) => request({ url: '/v1/node-check/catalog/publish', method: 'post', data: { policy } });
