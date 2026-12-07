/** Personal spreadsheet UI. Copy this file into Extensions → Apps Script. */
function onOpen() {
  SpreadsheetApp.getUi().createMenu('Финансы')
    .addItem('Подготовить листы', 'setupSheets')
    .addItem('Адрес API', 'configureAPI')
    .addItem('Регистрация', 'registerUser')
    .addItem('Вход', 'loginUser')
    .addItem('Отправить бюджеты', 'sendBudgets')
    .addItem('Импортировать транзакции', 'sendTransactions')
    .addItem('Получить отчёт', 'loadReport')
    .addItem('Включить отправку по флажку', 'enableAutoSend')
    .addToUi();
}
function setupSheets() {
  const ss = SpreadsheetApp.getActive();
  [['Transactions', ['amount','category','description','date','status','send']],
   ['Budgets', ['category','limit','status']],
   ['Report', ['category','total','limit','used_percent']]].forEach(([name, headers]) => {
    const sheet = ss.getSheetByName(name) || ss.insertSheet(name);
    if (sheet.getLastRow() === 0) sheet.appendRow(headers);
    sheet.setFrozenRows(1);
    if (name === 'Transactions') {
      sheet.getRange('D2:D1000').setNumberFormat('yyyy-mm-dd');
      sheet.getRange('F2:F1000').insertCheckboxes();
    }
  });
}
function promptValue(title) {
  const result = SpreadsheetApp.getUi().prompt(title, SpreadsheetApp.getUi().ButtonSet.OK_CANCEL);
  return result.getSelectedButton() === SpreadsheetApp.getUi().Button.OK ? result.getResponseText() : null;
}
function configureAPI() {
  const url = promptValue('Публичный HTTPS-адрес Gateway (Apps Script не видит localhost)');
  if (url === null) return;
  if (!/^https:\/\/[^/]+/.test(url)) throw new Error('Укажите HTTPS URL');
  const props = PropertiesService.getUserProperties();
  props.setProperty('API_URL', url.replace(/\/+$/, ''));
  props.deleteProperty('TOKEN');
}
function api(path, method, data, publicRequest) {
  const props = PropertiesService.getUserProperties();
  const base = props.getProperty('API_URL');
  if (!base) throw new Error('Сначала задайте публичный адрес API');
  const options = {method: method || 'get', muteHttpExceptions: true, headers: {}};
  if (!publicRequest) {
    const token = props.getProperty('TOKEN');
    if (!token) throw new Error('Сначала выполните вход');
    options.headers.Authorization = 'Bearer ' + token;
  }
  if (data !== undefined) {options.contentType = 'application/json'; options.payload = JSON.stringify(data);}
  const response = UrlFetchApp.fetch(base + path, options);
  const result = JSON.parse(response.getContentText());
  if (response.getResponseCode() >= 400) throw new Error(response.getResponseCode() + ': ' + result.error);
  return result;
}
function credentials(register) {
  const email = promptValue('Email'); if (email === null) return;
  const password = promptValue('Пароль (не сохраняется в таблице)'); if (password === null) return;
  const result = api('/auth/' + (register ? 'register' : 'login'), 'post', {email, password}, true);
  PropertiesService.getUserProperties().setProperty('TOKEN', result.access_token);
  SpreadsheetApp.getUi().alert('Вход выполнен; токен действует ' + result.expires_in + ' секунд');
}
function registerUser() { credentials(true); }
function loginUser() { credentials(false); }
function sendBudgets() {
  const sheet = SpreadsheetApp.getActive().getSheetByName('Budgets');
  if (sheet.getLastRow() < 2) return;
  sheet.getRange(2, 1, sheet.getLastRow()-1, 2).getValues().forEach((row, i) => {
    if (!row[0]) return;
    try {api('/api/budgets', 'post', {category:String(row[0]), limit:Number(row[1])}); sheet.getRange(i+2,3).setValue('accepted');}
    catch (e) {sheet.getRange(i+2,3).setValue(String(e.message));}
  });
}
function transaction(row) {
  const date = row[3] instanceof Date
    ? Utilities.formatDate(row[3], SpreadsheetApp.getActive().getSpreadsheetTimeZone(), 'yyyy-MM-dd') : String(row[3]);
  return {amount:Number(row[0]), category:String(row[1]), description:String(row[2]), date};
}
function sendTransactions() {
  const lock = LockService.getDocumentLock();
  if (!lock.tryLock(1000)) throw new Error("Уже выполняется отправка");
  try {
  const sheet = SpreadsheetApp.getActive().getSheetByName('Transactions');
  if (sheet.getLastRow() < 2) return;
  const records = sheet.getRange(2,1,sheet.getLastRow()-1,6).getValues()
    .map((row,i)=>({row,index:i+2})).filter(item=>item.row[0] !== '' && !item.row[4]);
  if (!records.length) return;
  try {
    const result = api('/api/transactions/bulk?workers=4', 'post', records.map(item=>transaction(item.row)));
    const failures = new Map(result.errors.map(error=>[error.index,error.error]));
    records.forEach((item,i)=>sheet.getRange(item.index,5).setValue(failures.has(i) ? 'rejected: '+failures.get(i) : 'accepted'));
  } catch (e) {
    // A canceled import may have committed some records: never retry blindly.
    records.forEach(item=>sheet.getRange(item.index,5).setValue('проверьте API перед повтором: '+e.message));
    throw e;
  }
  } finally {lock.releaseLock();}
}
function loadReport() {
  const from = promptValue('Начало периода: YYYY-MM-DD'); if (from === null) return;
  const to = promptValue('Конец периода: YYYY-MM-DD'); if (to === null) return;
  const result = api('/api/reports/details?from='+encodeURIComponent(from)+'&to='+encodeURIComponent(to));
  const sheet = SpreadsheetApp.getActive().getSheetByName('Report');
  sheet.clearContents(); sheet.appendRow(['category','total','limit','used_percent']);
  const rows = result.categories.map(row=>[row.category,row.total,row.limit === null ? '' : row.limit,row.used_percent === null ? '' : row.used_percent]);
  rows.push(['TOTAL',result.total,'','']);
  sheet.getRange(2,1,rows.length,4).setValues(rows);
}
function enableAutoSend() {
  ScriptApp.getProjectTriggers().filter(t=>t.getHandlerFunction()==='sendCheckedRow').forEach(t=>ScriptApp.deleteTrigger(t));
  ScriptApp.newTrigger('sendCheckedRow').forSpreadsheet(SpreadsheetApp.getActive()).onEdit().create();
}
function sendCheckedRow(event) {
  const range = event.range;
  if (range.getSheet().getName() !== 'Transactions' || range.getColumn() !== 6 || range.getRow() < 2 || event.value !== 'TRUE') return;
  const lock = LockService.getDocumentLock(); if (!lock.tryLock(1000)) return;
  try {
    const sheet = range.getSheet(); const row = sheet.getRange(range.getRow(),1,1,6).getValues()[0];
    if (row[4]) return;
    try {api('/api/transactions','post',transaction(row)); sheet.getRange(range.getRow(),5).setValue('accepted');}
    catch (e) {sheet.getRange(range.getRow(),5).setValue('проверьте API перед повтором: '+e.message);}
  } finally {lock.releaseLock();}
}
