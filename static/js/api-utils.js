// Promise wrappers around invigil.call for the proctor, archive and
// evaluator pages. Requests go to POST /api/<group>/<fn> with the session
// cookie and CSRF token (see invigil.js); nothing else is sent.

/**
 * Call an API method.
 * @param {Object} options
 * @param {string} options.method - e.g. "proctor.get_proctor_candidates"
 * @param {Object} [options.args]
 * @param {Function} [options.callback] - called with the response
 * @param {Function} [options.error] - called with an Error
 * @returns {Promise<Object>} the response, `{ message: ... }`
 */
function apiCall(options) {
  options = options || {};
  if (!options.method) {
    return Promise.reject(new Error("Method is required for API calls"));
  }
  return new Promise(function (resolve, reject) {
    invigil.call({
      method: options.method,
      args: options.args || {},
      type: options.type || "POST",
      silent: true,
      callback: function (data) {
        if (typeof options.callback === "function") options.callback(data);
        resolve(data);
      },
      error: function (xhr) {
        var msg = (xhr && xhr.responseJSON && xhr.responseJSON.message) || "Request failed";
        var err = new Error(msg);
        err.status = xhr ? xhr.status : 0;
        if (typeof options.error === "function") options.error(err);
        reject(err);
      },
    });
  });
}

window.apiCall = apiCall;
window.authApiCall = apiCall;
