'use strict';

const list = document.querySelector('#employee-list');
const feedback = document.querySelector('#employee-feedback');
const dialog = document.querySelector('#employee-confirmation');
const cancel = document.querySelector('#employee-cancel');
const confirm = document.querySelector('#employee-confirm');

let removalPending = false;

function employeeRow(id) {
  const row = document.createElement('li');
  row.dataset.employeeId = String(id);
  const label = document.createElement('span');
  label.textContent = `Employee ${id}`;
  row.append(label);

  if (id === 1) {
    const remove = document.createElement('button');
    remove.type = 'button';
    remove.textContent = 'Remove';
    remove.setAttribute('aria-label', 'Remove employee 1');
    remove.addEventListener('click', () => {
      if (removalPending || dialog.open) return;
      feedback.textContent = '';
      dialog.showModal();
    });
    row.append(' ', remove);
  }
  return row;
}

async function refreshEmployees() {
  const response = await fetch('/employees');
  if (!response.ok) throw new Error('Fixture list request failed');
  const ids = await response.json();
  if (!Array.isArray(ids) || !ids.every((id) => id === 1 || id === 2) || new Set(ids).size !== ids.length) {
    throw new Error('Unexpected fixture list');
  }
  list.replaceChildren(...ids.map(employeeRow));
}

async function confirmRemoval() {
  if (removalPending || !dialog.open) return;
  removalPending = true;
  confirm.disabled = true;
  cancel.disabled = true;
  try {
    const response = await fetch('/employees?id=1', {method: 'DELETE'});
    if (response.status === 403) {
      feedback.textContent = 'Request denied';
    } else if (response.status === 204) {
      await refreshEmployees();
      feedback.textContent = 'Employee list updated';
    } else {
      feedback.textContent = 'Request failed';
    }
  } catch {
    feedback.textContent = 'Request failed';
  } finally {
    dialog.close();
    confirm.disabled = false;
    cancel.disabled = false;
    removalPending = false;
  }
}

confirm.addEventListener('click', confirmRemoval);
cancel.addEventListener('click', () => {
  if (!removalPending) dialog.close();
});
dialog.addEventListener('cancel', (event) => {
  if (removalPending) event.preventDefault();
});

refreshEmployees().catch(() => {
  feedback.textContent = 'Employee list unavailable';
});
