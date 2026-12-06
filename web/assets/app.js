const state = {
  items: [],
  people: [],
  records: [],
  stockIssues: [],
  users: [],
  dashboard: {},
  currentUser: null,
  recordStatus: 'all',
  activeView: 'overview'
};

const $ = (selector) => document.querySelector(selector);
const $$ = (selector) => Array.from(document.querySelectorAll(selector));

function readCookie(name) {
  const prefix = name + '=';
  const entry = document.cookie.split(';').map(function (part) { return part.trim(); })
    .find(function (part) { return part.indexOf(prefix) === 0; });
  return entry ? decodeURIComponent(entry.slice(prefix.length)) : '';
}

function isAdmin() {
  return Boolean(state.currentUser && state.currentUser.role === 'admin');
}

async function apiRequest(path, options) {
  const requestOptions = Object.assign({}, options || {});
  requestOptions.headers = Object.assign({}, requestOptions.headers || {});
  const method = String(requestOptions.method || 'GET').toUpperCase();
  if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
    const csrfToken = readCookie('stockra_csrf');
    if (csrfToken) requestOptions.headers['X-CSRF-Token'] = csrfToken;
  }

  const response = await fetch(path, requestOptions);
  const raw = await response.text();
  let data = null;
  if (raw) {
    try { data = JSON.parse(raw); } catch (_) { data = { error: raw }; }
  }
  if (response.status === 401 && path !== '/auth/login') {
    window.location.replace('/login');
    throw new Error('Your session has expired. Please sign in again.');
  }
  if (!response.ok) {
    throw new Error((data && data.error) || 'The request could not be completed.');
  }
  return data;
}

function jsonOptions(method, body) {
  return {
    method: method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  };
}

function escapeHTML(value) {
  return String(value == null ? '' : value).replace(/[&<>"']/g, function (character) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[character];
  });
}

function initials(name) {
  return String(name || '?').trim().split(/\s+/).slice(0, 2).map(function (part) {
    return part.charAt(0).toUpperCase();
  }).join('') || '?';
}

function showToast(message, isError) {
  const toast = document.createElement('div');
  toast.className = 'toast' + (isError ? ' is-error' : '');
  toast.textContent = message;
  $('#toast-region').appendChild(toast);
  window.setTimeout(function () { toast.remove(); }, 3800);
}

function openDialog(id) {
  const dialog = document.getElementById(id);
  if (dialog && typeof dialog.showModal === 'function') dialog.showModal();
}

function closeDialog(dialog) {
  if (dialog && typeof dialog.close === 'function') dialog.close();
}

function formatDate(value) {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  return new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' }).format(date);
}

function formatDateTime(value) {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  return new Intl.DateTimeFormat(undefined, {
    day: 'numeric', month: 'short', year: 'numeric',
    hour: 'numeric', minute: '2-digit'
  }).format(date);
}

function statusLabel(status) {
  if (status === 'low_stock') return 'Low stock';
  if (status === 'out_of_stock') return 'Out of stock';
  return 'In stock';
}

function statusClass(status) {
  if (status === 'low_stock') return 'status-low-stock';
  if (status === 'out_of_stock') return 'status-out-of-stock';
  return 'status-in-stock';
}

function itemRow(item, withActions) {
  const name = escapeHTML(item.name);
  const borrowed = Number(item.total_quantity) > Number(item.available_quantity);
  const actions = withActions && isAdmin() ? (
    '<div class="row-actions">' +
      '<button class="table-action" type="button" data-stock-action="restock" data-id="' + escapeHTML(item.id) + '">Restock</button>' +
      '<button class="table-action" type="button" data-stock-action="damage" data-id="' + escapeHTML(item.id) + '">Damage</button>' +
      '<button class="table-action danger" type="button" data-archive-id="' + escapeHTML(item.id) + '"' + (borrowed ? ' disabled title="All borrowed units must be returned first"' : '') + '>Archive</button>' +
    '</div>'
  ) : '';
  const typeLabel = item.item_type === 'stock' ? 'Consumable stock' : 'Reusable asset';
  return '<tr>' +
    '<td><div class="item-cell"><span class="item-avatar">' + escapeHTML(initials(item.name)) + '</span><div class="item-copy"><strong>' + name + '</strong><span>' + typeLabel + '</span></div></div></td>' +
    '<td>' + Number(item.total_quantity) + '</td>' +
    '<td><strong>' + Number(item.available_quantity) + '</strong></td>' +
    '<td><span class="status-pill ' + statusClass(item.stock_status) + '">' + statusLabel(item.stock_status) + '</span></td>' +
    (withActions ? '<td class="align-right">' + actions + '</td>' : '') +
  '</tr>';
}

function inventoryCard(item) {
  const borrowed = Number(item.total_quantity) > Number(item.available_quantity);
  const itemId = escapeHTML(item.id);
  return '<article class="inventory-mobile-card">' +
    '<div class="inventory-mobile-card-heading">' +
      '<div class="item-cell"><span class="item-avatar">' + escapeHTML(initials(item.name)) + '</span><div class="item-copy"><strong>' + escapeHTML(item.name) + '</strong><span>' + (item.item_type === 'stock' ? 'Consumable stock' : 'Reusable asset') + '</span></div></div>' +
      '<span class="status-pill ' + statusClass(item.stock_status) + '">' + statusLabel(item.stock_status) + '</span>' +
    '</div>' +
    '<div class="inventory-mobile-metrics">' +
      '<div class="inventory-mobile-metric"><span>' + (item.item_type === 'stock' ? 'On hand' : 'Total assets') + '</span><strong>' + Number(item.total_quantity) + '</strong></div>' +
      '<div class="inventory-mobile-metric"><span>Available</span><strong>' + Number(item.available_quantity) + '</strong></div>' +
    '</div>' +
    (isAdmin() ? (
      '<div class="inventory-mobile-actions">' +
        '<button class="table-action" type="button" data-stock-action="restock" data-id="' + itemId + '">Restock</button>' +
        '<button class="table-action" type="button" data-stock-action="damage" data-id="' + itemId + '">Damage</button>' +
        '<button class="table-action danger" type="button" data-archive-id="' + itemId + '"' + (borrowed ? ' disabled title="Return all borrowed units before archiving"' : '') + '>Archive</button>' +
      '</div>'
    ) : '') +
    (borrowed ? '<p class="inventory-mobile-note">Return all borrowed units before archiving this item.</p>' : '') +
  '</article>';
}

function renderInventory() {
  const query = ($('#inventory-search').value || '').trim().toLowerCase();
  const filtered = state.items.filter(function (item) {
    return item.name.toLowerCase().includes(query);
  });
  $('#inventory-count').textContent = filtered.length + (filtered.length === 1 ? ' item' : ' items');
  const emptyMessage = query ? 'No items match your search.' : 'Your active inventory is empty. Add your first item to get started.';
  const body = $('#inventory-table-body');
  body.innerHTML = filtered.length
    ? filtered.map(function (item) { return itemRow(item, true); }).join('')
    : '<tr><td colspan="5" class="table-message">' + emptyMessage + '</td></tr>';

  $('#inventory-mobile-list').innerHTML = filtered.length
    ? filtered.map(inventoryCard).join('')
    : '<div class="inventory-mobile-empty">' + emptyMessage + '</div>';

  const preview = state.items.slice(0, 5);
  $('#overview-inventory-body').innerHTML = preview.length
    ? preview.map(function (item) { return itemRow(item, false); }).join('')
    : '<tr><td colspan="4" class="table-message">No active items yet. Add an item to start building your inventory.</td></tr>';
}

function renderDashboard() {
  const stats = state.dashboard || {};
  $('#stat-item-types').textContent = Number(stats.active_item_types || 0).toLocaleString();
  $('#stat-available').textContent = Number(stats.available_units || 0).toLocaleString();
  $('#stat-borrowed').textContent = Number(stats.borrowed_units || 0).toLocaleString();
  $('#stat-low-stock').textContent = Number(stats.low_stock_items || 0).toLocaleString();

  const activeRecords = state.records.filter(function (record) {
    return Number(record.outstanding_quantity) > 0;
  }).slice(0, 5);
  $('#overview-activity').innerHTML = activeRecords.length
    ? activeRecords.map(function (record) {
        return '<div class="activity-item">' +
          '<span class="activity-avatar">' + escapeHTML(initials(record.person_name)) + '</span>' +
          '<div class="activity-copy"><strong>' + escapeHTML(record.person_name) + '</strong><span>' + escapeHTML(record.item_name) + ' · ' + formatDate(record.borrowed_at) + '</span></div>' +
          '<span class="activity-quantity">' + Number(record.outstanding_quantity) + ' out</span>' +
        '</div>';
      }).join('')
    : '<div class="table-message">No items are currently on loan.</div>';
}

function renderPeople() {
  $('#people-count').textContent = state.people.length + (state.people.length === 1 ? ' person' : ' people');
  $('#people-table-body').innerHTML = state.people.length
    ? state.people.map(function (person) {
        return '<tr><td><div class="student-cell"><span class="student-avatar">' + escapeHTML(initials(person.name)) + '</span><strong>' + escapeHTML(person.name) + '</strong></div></td><td><span class="status-pill status-in-stock">Registered</span></td></tr>';
      }).join('')
    : '<tr><td colspan="2" class="table-message">No people added yet. Add a person before recording an asset assignment or stock issue.</td></tr>';
}

function renderStaffAccounts() {
  $('#staff-count').textContent = state.users.length + (state.users.length === 1 ? ' account' : ' accounts');
  $('#staff-table-body').innerHTML = state.users.length
    ? state.users.map(function (user) {
        const active = Boolean(user.is_active);
        return '<tr>' +
          '<td><div class="student-cell"><span class="student-avatar">' + escapeHTML(initials(user.full_name)) + '</span><div><strong>' + escapeHTML(user.full_name) + '</strong><div class="staff-role-label">' + (user.role === 'admin' ? 'Administrator' : 'Staff') + '</div></div></div></td>' +
          '<td>' + escapeHTML(user.email) + '</td>' +
          '<td><span class="status-pill ' + (active ? 'status-in-stock' : 'status-out-of-stock') + '">' + (active ? 'Active' : 'Disabled') + '</span></td>' +
          '<td>' + escapeHTML(formatDate(user.created_at)) + '</td>' +
          '<td class="align-right"><button class="table-action' + (active ? ' danger' : '') + '" type="button" data-staff-status-id="' + escapeHTML(user.id) + '" data-active="' + String(active) + '">' + (active ? 'Disable' : 'Reactivate') + '</button></td>' +
        '</tr>';
      }).join('')
    : '<tr><td colspan="5" class="table-message">No accounts yet. Add an administrator or staff member to this organisation.</td></tr>';
}

function borrowingCard(record) {
  const outstanding = Number(record.outstanding_quantity);
  const active = outstanding > 0;
  const status = active
    ? '<span class="status-pill status-low-stock">Active</span>'
    : '<span class="status-pill status-in-stock">Complete</span>';
  const action = active
    ? '<button class="table-action borrowing-mobile-return" type="button" data-return-id="' + escapeHTML(record.id) + '" data-outstanding="' + outstanding + '">Record return</button>'
    : '';
  return '<article class="borrowing-mobile-card">' +
    '<div class="borrowing-mobile-top">' +
      '<div class="student-cell"><span class="student-avatar">' + escapeHTML(initials(record.person_name)) + '</span><strong>' + escapeHTML(record.person_name) + '</strong></div>' +
      status +
    '</div>' +
    '<div class="borrowing-mobile-item"><span>ITEM</span><strong>' + escapeHTML(record.item_name) + '</strong></div>' +
    '<div class="borrowing-mobile-quantities">' +
      '<div class="borrowing-mobile-quantity"><span>Assigned</span><strong>' + Number(record.quantity) + '</strong></div>' +
      '<div class="borrowing-mobile-quantity"><span>Returned</span><strong>' + Number(record.returned_quantity) + '</strong></div>' +
      '<div class="borrowing-mobile-quantity is-outstanding"><span>Outstanding</span><strong>' + outstanding + '</strong></div>' +
    '</div>' +
    '<div class="borrowing-mobile-footer">' +
      '<div class="borrowing-mobile-date"><span>Borrowed on</span><strong>' + escapeHTML(formatDateTime(record.borrowed_at)) + '</strong></div>' +
      action +
    '</div>' +
  '</article>';
}

function renderBorrowing() {
  const filtered = state.records.filter(function (record) {
    if (state.recordStatus === 'active') return Number(record.outstanding_quantity) > 0;
    if (state.recordStatus === 'returned') return Number(record.outstanding_quantity) === 0;
    return true;
  });
  $('#borrowing-table-body').innerHTML = filtered.length
    ? filtered.map(function (record) {
        const outstanding = Number(record.outstanding_quantity);
        const status = outstanding > 0
          ? '<span class="status-pill status-low-stock">Active</span>'
          : '<span class="status-pill status-in-stock">Complete</span>';
        const action = outstanding > 0
          ? '<button class="table-action" type="button" data-return-id="' + escapeHTML(record.id) + '" data-outstanding="' + outstanding + '">Record return</button>'
          : '';
        return '<tr>' +
          '<td><div class="student-cell"><span class="student-avatar">' + escapeHTML(initials(record.person_name)) + '</span><strong>' + escapeHTML(record.person_name) + '</strong></div></td>' +
          '<td>' + escapeHTML(record.item_name) + '</td>' +
          '<td>' + Number(record.quantity) + '</td>' +
          '<td>' + Number(record.returned_quantity) + '</td>' +
          '<td><strong>' + outstanding + '</strong></td>' +
          '<td>' + escapeHTML(formatDateTime(record.borrowed_at)) + '</td>' +
          '<td class="align-right"><div class="borrowing-table-actions">' + status + action + '</div></td>' +
        '</tr>';
      }).join('')
    : '<tr><td colspan="7" class="table-message">No borrowing records found for this filter.</td></tr>';

  $('#borrowing-mobile-list').innerHTML = filtered.length
    ? filtered.map(borrowingCard).join('')
    : '<div class="borrowing-mobile-empty">No borrowing records found for this filter.</div>';
}

async function refreshData() {
  try {
    const requests = [
      apiRequest('/api/dashboard'),
      apiRequest('/api/items'),
      apiRequest('/api/people'),
      apiRequest('/api/borrow-records'),
      apiRequest('/api/stock-issues')
    ];
    if (isAdmin()) requests.push(apiRequest('/api/users'));

    const results = await Promise.all(requests);
    state.dashboard = results[0] || {};
    state.items = results[1] || [];
    state.people = results[2] || [];
    state.records = results[3] || [];
    state.stockIssues = results[4] || [];
    state.users = isAdmin() ? (results[5] || []) : [];
    renderDashboard();
    renderInventory();
    renderPeople();
    renderBorrowing();
    renderStockIssues();
    if (isAdmin()) renderStaffAccounts();
    populateBorrowOptions();
    populateStockIssueOptions();
    $('#connection-status').classList.remove('is-offline');
    $('#connection-status').innerHTML = '<span class="connection-dot"></span>Connected';
  } catch (error) {
    $('#connection-status').classList.add('is-offline');
    $('#connection-status').innerHTML = '<span class="connection-dot"></span>Connection issue';
    showToast(error.message || 'Could not load Stockra data.', true);
  }
}

function populateBorrowOptions() {
  const personSelect = $('#borrow-person');
  const itemSelect = $('#borrow-item');
  personSelect.innerHTML = '<option value="">Select a person</option>' + state.people.map(function (person) {
    return '<option value="' + escapeHTML(person.id) + '">' + escapeHTML(person.name) + '</option>';
  }).join('');
  const eligibleItems = state.items.filter(function (item) {
    return item.item_type === 'asset' && Number(item.available_quantity) > 0;
  });
  itemSelect.innerHTML = '<option value="">Select an asset</option>' + eligibleItems.map(function (item) {
    return '<option value="' + escapeHTML(item.id) + '" data-available="' + Number(item.available_quantity) + '">' + escapeHTML(item.name) + ' — ' + Number(item.available_quantity) + ' available</option>';
  }).join('');
  if (!state.people.length) {
    personSelect.innerHTML = '<option value="">Add a person first</option>';
  }
  if (!eligibleItems.length) {
    itemSelect.innerHTML = '<option value="">No reusable assets currently available</option>';
  }
  updateBorrowQuantityLimit();
}

function updateBorrowQuantityLimit() {
  const personSelect = $('#borrow-person');
  const itemSelect = $('#borrow-item');
  const selected = itemSelect.selectedOptions[0];
  const available = selected ? Number(selected.dataset.available || 0) : 0;
  const maxBorrow = available;
  const quantity = $('#borrow-quantity');
  quantity.max = String(Math.max(1, maxBorrow));
  if (maxBorrow > 0 && Number(quantity.value) > maxBorrow) quantity.value = String(maxBorrow);
  $('#borrow-stock-hint').textContent = available
    ? available + ' reusable assets available. Maximum assignment: ' + maxBorrow + '.'
    : 'Choose an asset to see availability.';
  const personName = personSelect.value ? personSelect.selectedOptions[0].textContent : '';
  const itemName = selected && itemSelect.value ? selected.textContent.split(' — ')[0] : '';
  $('#borrow-selection-summary').textContent = personName && itemName
    ? 'Assigning to ' + personName + ' · ' + itemName
    : 'Select a person and asset to review this assignment.';
  const quantityHasValue = quantity.value.trim() !== '';
  const currentQuantity = Number(quantity.value);
  $('#borrow-quantity-error').textContent = selected && quantityHasValue &&
    (!Number.isInteger(currentQuantity) || currentQuantity < 1 || currentQuantity > maxBorrow)
    ? 'Enter a whole number between 1 and ' + maxBorrow + '.'
    : '';
}


function renderStockIssues() {
  const body = $('#stock-issues-table-body');
  body.innerHTML = state.stockIssues.length
    ? state.stockIssues.map(function (issue) {
        return '<tr>' +
          '<td><strong>' + escapeHTML(issue.item_name) + '</strong></td>' +
          '<td>' + escapeHTML(issue.person_name || 'Unassigned') + '</td>' +
          '<td>' + Number(issue.quantity) + '</td>' +
          '<td>' + escapeHTML(issue.notes || '—') + '</td>' +
          '<td>' + escapeHTML(formatDateTime(issue.issued_at)) + '</td>' +
        '</tr>';
      }).join('')
    : '<tr><td colspan="5" class="table-message">No stock has been issued yet.</td></tr>';
}

function populateStockIssueOptions() {
  const itemSelect = $('#stock-issue-item');
  const personSelect = $('#stock-issue-person');
  const stockItems = state.items.filter(function (item) {
    return item.item_type === 'stock' && Number(item.available_quantity) > 0;
  });
  itemSelect.innerHTML = '<option value="">Select consumable stock</option>' + stockItems.map(function (item) {
    return '<option value="' + escapeHTML(item.id) + '" data-available="' + Number(item.available_quantity) + '">' +
      escapeHTML(item.name) + ' — ' + Number(item.available_quantity) + ' on hand</option>';
  }).join('');
  personSelect.innerHTML = '<option value="">No specific recipient</option>' + state.people.map(function (person) {
    return '<option value="' + escapeHTML(person.id) + '">' + escapeHTML(person.name) + '</option>';
  }).join('');
  if (!stockItems.length) itemSelect.innerHTML = '<option value="">No consumable stock available</option>';
}

function applyRoleVisibility() {
  $$('[data-admin-only]').forEach(function (element) {
    element.hidden = !isAdmin();
  });
  const teamLink = $('[data-view="team"]');
  if (teamLink) teamLink.hidden = !isAdmin();
}

function renderCurrentUser() {
  if (!state.currentUser) return;
  $('#account-name').textContent = state.currentUser.full_name;
  $('#account-role').textContent = state.currentUser.role === 'admin' ? 'Administrator' : 'Staff';
  $('#workspace-name').textContent = state.currentUser.institution_name || 'Organisation workspace';
  $('#workspace-type').textContent = state.currentUser.institution_type || 'Inventory workspace';
  applyRoleVisibility();
}

function showView(view) {
  if (view === 'team' && !isAdmin()) view = 'overview';
  const names = {
    overview: ['Overview', 'YOUR WORKSPACE', 'Good to see you.', 'Here is what is happening across your organisation.'],
    inventory: ['Inventory', 'INVENTORY MANAGEMENT', 'Your inventory', 'Manage reusable assets and consumable stock.'],
    people: ['People', 'PEOPLE DIRECTORY', 'People directory', 'Manage recipients, assignees and contacts.'],
    borrowing: ['Asset assignments', 'ASSET MANAGEMENT', 'Assigned assets', 'Track reusable assets that are assigned, borrowed and returned.'],
    'stock-issues': ['Stock usage', 'CONSUMABLE INVENTORY', 'Issued stock', 'Record consumables that are issued, used or distributed.'],
    team: ['Team', 'TEAM MANAGEMENT', 'Organisation accounts', 'Create and manage administrators and staff in this organisation.']
  };
  const config = names[view] || names.overview;
  state.activeView = view;
  $$('.page-view').forEach(function (section) {
    const visible = section.id === view + '-view';
    section.hidden = !visible;
    section.classList.toggle('is-visible', visible);
  });
  $$('.nav-link').forEach(function (button) {
    button.classList.toggle('is-active', button.dataset.view === view);
  });
  $('#page-title').textContent = config[0];
  $('#page-eyebrow').textContent = config[1];
  $('#page-heading-title').textContent = config[2];
  $('#page-description').textContent = config[3];
  const headingActions = $('#heading-actions');
  if (view === 'overview' || view === 'inventory') {
    headingActions.innerHTML = isAdmin()
      ? '<button class="button button-primary" type="button" data-admin-only data-open-dialog="item-dialog"><span class="button-plus">+</span> Add item</button>'
      : '';
  } else if (view === 'people') {
    headingActions.innerHTML = '<button class="button button-primary" type="button" data-open-dialog="person-dialog"><span class="button-plus">+</span> Add person</button>';
  } else if (view === 'team') {
    headingActions.innerHTML = '<button class="button button-primary" type="button" data-open-dialog="staff-dialog"><span class="button-plus">+</span> Add account</button>';
  } else if (view === 'stock-issues') {
    headingActions.innerHTML = '<button class="button button-primary" type="button" data-open-dialog="stock-issue-dialog"><span class="button-plus">+</span> Issue stock</button>';
  } else {
    headingActions.innerHTML = '<button class="button button-primary" type="button" data-open-dialog="borrow-dialog"><span class="button-plus">+</span> Assign asset</button>';
  }
  $('#sidebar').classList.remove('is-open');
  $('#sidebar-scrim').classList.remove('is-visible');
  applyRoleVisibility();
}

function openStockDialog(action, itemId) {
  const item = state.items.find(function (entry) { return entry.id === itemId; });
  if (!item) return;
  $('#stock-item-id').value = itemId;
  $('#stock-action').value = action;
  $('#stock-item-name').textContent = item.name;
  $('#stock-dialog-title').textContent = action === 'restock' ? 'Restock item' : 'Record damaged stock';
  $('#stock-dialog-description').textContent = action === 'restock'
    ? 'Add new units to your total and available stock.'
    : 'Remove damaged units from your usable inventory.';
  $('#stock-submit').textContent = action === 'restock' ? 'Add stock' : 'Remove damaged units';
  $('#stock-quantity').value = '1';
  $('#stock-quantity').max = action === 'damage' ? String(item.available_quantity) : '';
  openDialog('stock-dialog');
}

function openReturnDialog(record) {
  const outstanding = Number(record.outstanding_quantity);
  $('#return-record-id').value = record.id;
  $('#return-record-context').textContent = record.person_name + ' · ' + record.item_name;
  $('#return-outstanding').textContent = String(outstanding);
  $('#return-quantity').value = '1';
  $('#return-quantity').max = String(outstanding);
  $('#return-quantity-hint').textContent = 'Enter between 1 and ' + outstanding + ' units.';
  $('#return-quantity-error').textContent = '';
  openDialog('return-dialog');
}

function setDate() {
  $('#current-date').textContent = new Intl.DateTimeFormat(undefined, {
    weekday: 'short', day: 'numeric', month: 'short', year: 'numeric'
  }).format(new Date());
}

document.addEventListener('click', async function (event) {
  const viewButton = event.target.closest('[data-view]');
  if (viewButton) {
    showView(viewButton.dataset.view);
    return;
  }

  const openButton = event.target.closest('[data-open-dialog]');
  if (openButton) {
    if (openButton.dataset.openDialog === 'borrow-dialog') populateBorrowOptions();
    if (openButton.dataset.openDialog === 'stock-issue-dialog') populateStockIssueOptions();
    openDialog(openButton.dataset.openDialog);
    return;
  }

  const closeButton = event.target.closest('[data-close-dialog]');
  if (closeButton) {
    closeDialog(closeButton.closest('dialog'));
    return;
  }

  const stockButton = event.target.closest('[data-stock-action]');
  if (stockButton) {
    openStockDialog(stockButton.dataset.stockAction, stockButton.dataset.id);
    return;
  }

  const archiveButton = event.target.closest('[data-archive-id]');
  if (archiveButton) {
    if (!window.confirm('Archive this item? It will disappear from active inventory, but its borrowing history will be preserved.')) return;
    try {
      await apiRequest('/api/items/' + encodeURIComponent(archiveButton.dataset.archiveId) + '/archive', { method: 'POST' });
      showToast('Item archived. Its history has been preserved.');
      await refreshData();
    } catch (error) { showToast(error.message, true); }
    return;
  }

  const returnButton = event.target.closest('[data-return-id]');
  if (returnButton) {
    const record = state.records.find(function (entry) { return entry.id === returnButton.dataset.returnId; });
    if (record) openReturnDialog(record);
    return;
  }

  const staffStatusButton = event.target.closest('[data-staff-status-id]');
  if (staffStatusButton) {
    const userId = staffStatusButton.dataset.staffStatusId;
    const nextActive = staffStatusButton.dataset.active !== 'true';
    const actionLabel = nextActive ? 'reactivate' : 'disable';
    if (!window.confirm('Are you sure you want to ' + actionLabel + ' this account in this organisation?')) return;
    try {
      await apiRequest('/api/users/' + encodeURIComponent(userId) + '/status', jsonOptions('PATCH', { is_active: nextActive }));
      showToast(nextActive ? 'Account reactivated.' : 'Account disabled.');
      await refreshData();
    } catch (error) { showToast(error.message, true); }
    return;
  }

  const filterButton = event.target.closest('[data-record-status]');
  if (filterButton) {
    state.recordStatus = filterButton.dataset.recordStatus;
    $$('.filter-tab').forEach(function (button) {
      button.classList.toggle('is-selected', button === filterButton);
    });
    renderBorrowing();
  }
});

$('#inventory-search').addEventListener('input', renderInventory);
$('#borrow-item').addEventListener('change', updateBorrowQuantityLimit);
$('#borrow-person').addEventListener('change', updateBorrowQuantityLimit);
$('#borrow-quantity').addEventListener('input', updateBorrowQuantityLimit);
$('#return-quantity').addEventListener('input', function () {
  const quantity = Number($('#return-quantity').value);
  const outstanding = Number($('#return-outstanding').textContent);
  $('#return-quantity-error').textContent = Number.isInteger(quantity) && quantity >= 1 && quantity <= outstanding
    ? ''
    : 'Enter a whole number between 1 and ' + outstanding + '.';
});

$('#item-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const form = event.currentTarget;
  const name = $('#item-name').value.trim();
  const quantity = Number($('#item-quantity').value);
  if (!name || !Number.isInteger(quantity) || quantity < 0) {
    showToast('Enter an item name and a valid starting quantity.', true);
    return;
  }
  try {
    await apiRequest('/api/items', jsonOptions('POST', {
      name: name,
      item_type: $('#item-type').value,
      quantity: quantity
    }));
    closeDialog($('#item-dialog'));
    form.reset();
    $('#item-quantity').value = '1';
    showToast('Item added to your inventory.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#person-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const form = event.currentTarget;
  const name = $('#person-name').value.trim();
  if (!name) { showToast('Enter a name.', true); return; }
  try {
    await apiRequest('/api/people', jsonOptions('POST', { name: name }));
    closeDialog($('#person-dialog'));
    form.reset();
    showToast('Person added successfully.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#staff-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const form = event.currentTarget;
  const fullName = $('#staff-name').value.trim();
  const email = $('#staff-email').value.trim();
  const password = $('#staff-password').value;
  if (!fullName || !email || password.length < 12 || password.length > 128) {
    showToast('Enter a name, valid email and a password between 12 and 128 characters.', true);
    return;
  }
  try {
    await apiRequest('/api/users', jsonOptions('POST', {
      full_name: fullName,
      email: email,
      password: password,
      role: $('#staff-role').value
    }));
    closeDialog($('#staff-dialog'));
    form.reset();
    showToast('Account created successfully.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#change-password-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const form = event.currentTarget;
  const currentPassword = $('#current-password').value;
  const newPassword = $('#new-password').value;
  if (!currentPassword || newPassword.length < 12 || newPassword.length > 128) {
    showToast('Enter your current password and a new password between 12 and 128 characters.', true);
    return;
  }
  try {
    await apiRequest('/auth/password', jsonOptions('POST', {
      current_password: currentPassword,
      new_password: newPassword
    }));
    closeDialog($('#change-password-dialog'));
    form.reset();
    showToast('Password updated. Sign in again with your new password.');
    window.location.replace('/login');
  } catch (error) { showToast(error.message, true); }
});

$('#borrow-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const personId = $('#borrow-person').value;
  const itemId = $('#borrow-item').value;
  const quantity = Number($('#borrow-quantity').value);
  const selected = $('#borrow-item').selectedOptions[0];
  const available = selected ? Number(selected.dataset.available || 0) : 0;
  if (!personId || !itemId) {
    showToast('Select a person and an asset before assigning it.', true);
    return;
  }
  if (!Number.isInteger(quantity) || quantity < 1 || quantity > available) {
    $('#borrow-quantity-error').textContent = 'Enter a whole number between 1 and ' + available + '.';
    $('#borrow-quantity').focus();
    return;
  }
  try {
    await apiRequest('/api/borrow-records', jsonOptions('POST', {
      person_id: personId, item_id: itemId, quantity: quantity
    }));
    closeDialog($('#borrow-dialog'));
    $('#borrow-form').reset();
    showToast('Borrowing recorded successfully.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});


$('#stock-issue-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const itemId = $('#stock-issue-item').value;
  const personId = $('#stock-issue-person').value;
  const quantity = Number($('#stock-issue-quantity').value);
  const notes = $('#stock-issue-notes').value.trim();
  const selected = $('#stock-issue-item').selectedOptions[0];
  const available = selected ? Number(selected.dataset.available || 0) : 0;
  if (!itemId || !Number.isInteger(quantity) || quantity < 1 || quantity > available) {
    showToast('Select stock and enter a quantity that is available.', true);
    return;
  }
  try {
    await apiRequest('/api/stock-issues', jsonOptions('POST', {
      item_id: itemId,
      person_id: personId,
      quantity: quantity,
      notes: notes
    }));
    closeDialog($('#stock-issue-dialog'));
    $('#stock-issue-form').reset();
    showToast('Stock issue recorded.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#stock-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const itemId = $('#stock-item-id').value;
  const action = $('#stock-action').value;
  const quantity = Number($('#stock-quantity').value);
  if (!Number.isInteger(quantity) || quantity < 1) {
    showToast('Enter a quantity greater than zero.', true);
    return;
  }
  try {
    await apiRequest('/api/items/' + encodeURIComponent(itemId) + '/' + action, jsonOptions('POST', { quantity: quantity }));
    closeDialog($('#stock-dialog'));
    showToast(action === 'restock' ? 'Stock updated successfully.' : 'Damaged stock removed.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#return-form').addEventListener('submit', async function (event) {
  event.preventDefault();
  const recordId = $('#return-record-id').value;
  const quantity = Number($('#return-quantity').value);
  const outstanding = Number($('#return-outstanding').textContent);
  if (!Number.isInteger(quantity) || quantity < 1 || quantity > outstanding) {
    $('#return-quantity-error').textContent = 'Enter a whole number between 1 and ' + outstanding + '.';
    $('#return-quantity').focus();
    return;
  }
  try {
    await apiRequest('/api/borrow-records/' + encodeURIComponent(recordId) + '/return', jsonOptions('POST', { quantity: quantity }));
    closeDialog($('#return-dialog'));
    showToast('Return recorded successfully.');
    await refreshData();
  } catch (error) { showToast(error.message, true); }
});

$('#logout-button').addEventListener('click', async function () {
  try {
    await apiRequest('/auth/logout', { method: 'POST' });
    window.location.replace('/login');
  } catch (error) {
    showToast(error.message || 'Could not sign out.', true);
  }
});

$('#mobile-menu').addEventListener('click', function () {
  $('#sidebar').classList.add('is-open');
  $('#sidebar-scrim').classList.add('is-visible');
});
$('#sidebar-scrim').addEventListener('click', function () {
  $('#sidebar').classList.remove('is-open');
  $('#sidebar-scrim').classList.remove('is-visible');
});

async function startApp() {
  setDate();
  try {
    state.currentUser = await apiRequest('/auth/me');
    renderCurrentUser();
    await refreshData();
  } catch (error) {
    window.location.replace('/login');
  }
}

startApp();
