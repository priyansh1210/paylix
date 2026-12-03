package com.paylix.data.api

import com.paylix.data.model.*
import retrofit2.http.*

interface PaylixApi {

    @POST("auth/send-otp")
    suspend fun sendOtp(@Body request: SendOtpRequest): GenericResponse

    @POST("auth/register")
    suspend fun register(@Body request: RegisterRequest): RegisterResponse

    @POST("auth/login")
    suspend fun login(@Body request: LoginRequest): AuthResponse

    @POST("auth/logout")
    suspend fun logout(): GenericResponse

    @GET("wallet/balance")
    suspend fun getBalance(): WalletBalance

    @GET("wallet/history")
    suspend fun getHistory(): Map<String, List<TransactionRecord>>

    @POST("wallet/sync")
    suspend fun sync(): GenericResponse

    @POST("voucher/issue")
    suspend fun issueVoucher(@Body request: VoucherIssueRequest): VoucherIssueResponse

    @POST("voucher/credit-pending")
    suspend fun creditPending(@Body voucher: Voucher): GenericResponse

    @POST("voucher/cancel")
    suspend fun cancelVoucher(@Body request: VoucherCancelRequest): GenericResponse

    @POST("sync/upload-vouchers")
    suspend fun syncUpload(@Body request: SyncUploadRequest): SyncUploadResponse

    @POST("device/attest")
    suspend fun attestDevice(@Body request: AttestRequest): GenericResponse
}
