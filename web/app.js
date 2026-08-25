const get = async (path) => {
  const response = await fetch(path);
  if (!response.ok) throw new Error(`request failed: ${response.status}`);
  return response.json();
};

Promise.all([get('/healthz'), get('/api/v1/spaces'), get('/api/v1/prefixes'), get('/api/v1/leases')])
  .then(([health, spaces, prefixes, leases]) => {
    document.querySelector('#health').textContent = health.status === 'ok' ? 'Service online' : 'Service unavailable';
    document.querySelector('#spaces').textContent = spaces.count;
    document.querySelector('#prefixes').textContent = prefixes.count;
    document.querySelector('#leases').textContent = leases.count;
  })
  .catch(() => { document.querySelector('#health').textContent = 'Service unavailable'; });
